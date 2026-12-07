package app.warelay.dash

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.content.FileProvider
import java.io.File
import java.io.FileOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import kotlin.math.PI
import kotlin.math.exp
import kotlin.math.ln
import kotlin.math.pow
import kotlin.math.sin

/**
 * Notification sounds as files Android can play. The built-in ones are drawn here with the same notes as the
 * desktop app's; uploaded ones are fetched from the relay once and kept.
 */
object Sounds {
    private const val RATE = 44100

    private data class Note(val f: Double, val at: Double, val dur: Double, val wave: Char = 's', val gain: Double = 0.8, val to: Double? = null)

    private val builtIn: Map<String, List<Note>> = mapOf(
        "chime" to listOf(Note(880.0, 0.0, 0.45), Note(1318.5, 0.13, 0.7)),
        "ding" to listOf(Note(1568.0, 0.0, 0.9, 't', 0.6), Note(3136.0, 0.0, 0.4, gain = 0.15)),
        "bell" to listOf(Note(659.3, 0.0, 1.6, gain = 0.7), Note(1318.5, 0.0, 1.0, gain = 0.25), Note(1977.0, 0.0, 0.6, gain = 0.12)),
        "pop" to listOf(Note(380.0, 0.0, 0.09, gain = 0.7, to = 1100.0)),
        "cash" to listOf(Note(1568.0, 0.0, 0.08, 'q', 0.25), Note(2093.0, 0.09, 0.5, 't', 0.6), Note(4186.0, 0.09, 0.3, gain = 0.15)),
        "parcel" to listOf(Note(110.0, 0.0, 0.09, 'n', 1.0), Note(110.0, 0.17, 0.09, 'n', 1.0), Note(784.0, 0.4, 0.35, gain = 0.5)),
        "alert" to listOf(Note(880.0, 0.0, 0.16, 't'), Note(660.0, 0.18, 0.16, 't'), Note(880.0, 0.36, 0.16, 't'), Note(660.0, 0.54, 0.16, 't')),
        "siren" to listOf(Note(600.0, 0.0, 0.6, 'w', 0.25, 1200.0), Note(1200.0, 0.6, 0.6, 'w', 0.25, 600.0)),
        "soft" to listOf(Note(523.3, 0.0, 0.5, gain = 0.35), Note(659.3, 0.12, 0.6, gain = 0.3)),
    )

    fun isBuiltIn(id: String) = id in builtIn || id == "none"

    /** A content address for the sound, made if needed, or null for silence or a sound that can't be had. */
    fun uri(context: Context, id: String, mediaId: String?): Uri? {
        if (id == "none" || id.isBlank()) return null
        val dir = File(context.filesDir, "sounds").apply { mkdirs() }
        val file = if (id in builtIn) {
            File(dir, "$id.wav").also { if (!it.exists()) writeWav(it, render(builtIn.getValue(id))) }
        } else {
            val m = mediaId ?: return null
            File(dir, "custom-$m").also { f ->
                if (!f.exists()) {
                    val r = Relay(context).request("GET", "/api/dash/media/$m")
                    if (r.status != 200 || r.body.isEmpty()) return null
                    f.writeBytes(r.body)
                }
            }
        }
        val uri = FileProvider.getUriForFile(context, "app.warelay.dash.files", file)
        // The system plays channel sounds, and Android Auto its own; both need to read the file.
        for (pkg in listOf("com.android.systemui", "android", "com.google.android.projection.gearhead")) {
            context.grantUriPermission(pkg, uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        return uri
    }

    private fun render(notes: List<Note>): ShortArray {
        val end = notes.maxOf { it.at + it.dur } + 0.1
        val out = DoubleArray((end * RATE).toInt())
        val rnd = java.util.Random(7)
        for (n in notes) {
            val start = (n.at * RATE).toInt()
            val len = (n.dur * RATE).toInt()
            var phase = 0.0
            for (i in 0 until len) {
                val t = i.toDouble() / RATE
                val f = if (n.to != null) n.f * (n.to / n.f).pow(t / n.dur) else n.f
                phase += 2 * PI * f / RATE
                val attack = (t / 0.012).coerceAtMost(1.0)
                val env = attack * exp(ln(0.0001) * (t / n.dur))
                val x = phase / (2 * PI) % 1.0
                val v = when (n.wave) {
                    't' -> 4 * kotlin.math.abs(x - 0.5) - 1
                    'q' -> if (x < 0.5) 1.0 else -1.0
                    'w' -> 2 * x - 1
                    'n' -> (rnd.nextDouble() * 2 - 1) * (1 - i.toDouble() / len).pow(4) * 0.6
                    else -> sin(phase)
                }
                val idx = start + i
                if (idx < out.size) out[idx] += v * n.gain * env * 0.32
            }
        }
        return ShortArray(out.size) { (out[it].coerceIn(-1.0, 1.0) * 32000).toInt().toShort() }
    }

    private fun writeWav(file: File, pcm: ShortArray) {
        val data = ByteBuffer.allocate(pcm.size * 2).order(ByteOrder.LITTLE_ENDIAN)
        pcm.forEach { data.putShort(it) }
        val h = ByteBuffer.allocate(44).order(ByteOrder.LITTLE_ENDIAN)
        h.put("RIFF".toByteArray()).putInt(36 + pcm.size * 2).put("WAVE".toByteArray())
        h.put("fmt ".toByteArray()).putInt(16).putShort(1).putShort(1).putInt(RATE).putInt(RATE * 2).putShort(2).putShort(16)
        h.put("data".toByteArray()).putInt(pcm.size * 2)
        FileOutputStream(file).use { it.write(h.array()); it.write(data.array()) }
    }
}
