// Alert sounds for the dashboards. The built-in ones are drawn with Web Audio, so they need no files and sound
// the same everywhere; uploaded ones play from the home PC's copy.

export interface SoundRef {
  id: string;
  built_in?: boolean;
  media?: string;
}

let ctx: AudioContext | null = null;
function audio(): AudioContext {
  ctx ??= new AudioContext();
  if (ctx.state === "suspended") void ctx.resume();
  return ctx;
}

type Note = { f: number; at: number; dur: number; type?: OscillatorType; gain?: number; to?: number };

function tones(notes: Note[]) {
  const a = audio();
  const start = a.currentTime + 0.02;
  const master = a.createGain();
  master.gain.value = 0.32;
  master.connect(a.destination);
  for (const n of notes) {
    const osc = a.createOscillator();
    const g = a.createGain();
    osc.type = n.type ?? "sine";
    osc.frequency.setValueAtTime(n.f, start + n.at);
    if (n.to) osc.frequency.exponentialRampToValueAtTime(n.to, start + n.at + n.dur);
    const peak = n.gain ?? 0.8;
    g.gain.setValueAtTime(0.0001, start + n.at);
    g.gain.exponentialRampToValueAtTime(peak, start + n.at + 0.012);
    g.gain.exponentialRampToValueAtTime(0.0001, start + n.at + n.dur);
    osc.connect(g).connect(master);
    osc.start(start + n.at);
    osc.stop(start + n.at + n.dur + 0.05);
  }
}

function knock(at: number) {
  const a = audio();
  const len = Math.floor(a.sampleRate * 0.09);
  const buf = a.createBuffer(1, len, a.sampleRate);
  const data = buf.getChannelData(0);
  for (let i = 0; i < len; i++) data[i] = (Math.random() * 2 - 1) * Math.pow(1 - i / len, 4);
  const src = a.createBufferSource();
  src.buffer = buf;
  const filter = a.createBiquadFilter();
  filter.type = "lowpass";
  filter.frequency.value = 520;
  const g = a.createGain();
  g.gain.value = 1.6;
  src.connect(filter).connect(g).connect(a.destination);
  src.start(a.currentTime + 0.02 + at);
}

const BUILT_IN: Record<string, () => void> = {
  chime: () => tones([{ f: 880, at: 0, dur: 0.45 }, { f: 1318.5, at: 0.13, dur: 0.7 }]),
  ding: () => tones([{ f: 1568, at: 0, dur: 0.9, type: "triangle", gain: 0.6 }, { f: 3136, at: 0, dur: 0.4, gain: 0.15 }]),
  bell: () =>
    tones([
      { f: 659.3, at: 0, dur: 1.6, gain: 0.7 },
      { f: 1318.5, at: 0, dur: 1.0, gain: 0.25 },
      { f: 1977, at: 0, dur: 0.6, gain: 0.12 },
    ]),
  pop: () => tones([{ f: 380, to: 1100, at: 0, dur: 0.09, gain: 0.7 }]),
  cash: () =>
    tones([
      { f: 1568, at: 0, dur: 0.08, type: "square", gain: 0.25 },
      { f: 2093, at: 0.09, dur: 0.5, type: "triangle", gain: 0.6 },
      { f: 4186, at: 0.09, dur: 0.3, gain: 0.15 },
    ]),
  parcel: () => {
    knock(0);
    knock(0.17);
    tones([{ f: 784, at: 0.4, dur: 0.35, gain: 0.5 }]);
  },
  alert: () =>
    tones([
      { f: 880, at: 0, dur: 0.16, type: "triangle" },
      { f: 660, at: 0.18, dur: 0.16, type: "triangle" },
      { f: 880, at: 0.36, dur: 0.16, type: "triangle" },
      { f: 660, at: 0.54, dur: 0.16, type: "triangle" },
    ]),
  siren: () => tones([{ f: 600, to: 1200, at: 0, dur: 0.6, type: "sawtooth", gain: 0.25 }, { f: 1200, to: 600, at: 0.6, dur: 0.6, type: "sawtooth", gain: 0.25 }]),
  soft: () => tones([{ f: 523.3, at: 0, dur: 0.5, gain: 0.35 }, { f: 659.3, at: 0.12, dur: 0.6, gain: 0.3 }]),
  none: () => {},
};

let lastPlayed = 0;

/** Plays a sound. Several cards arriving together play once. */
export async function playSound(sound: SoundRef | undefined, mediaUrl: (id: string) => string, force = false) {
  const now = Date.now();
  if (!force && now - lastPlayed < 1500) return;
  lastPlayed = now;
  const id = sound?.id ?? "chime";
  try {
    if (sound && !sound.built_in && sound.media) {
      const el = new Audio(mediaUrl(sound.media));
      el.volume = 0.9;
      await el.play();
      return;
    }
    (BUILT_IN[id] ?? BUILT_IN.chime)();
  } catch {
    // The window may not be allowed to play sound until the user has clicked in it. The notification still shows.
  }
}
