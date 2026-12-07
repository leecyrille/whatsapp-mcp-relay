<script lang="ts">
  import { onMount } from "svelte";
  import { startDash } from "../lib/dash.svelte";
  import Dashboards from "../views/dash/Dashboards.svelte";
  import { webTransport } from "./transport";
  import { androidTransport, isAndroid } from "./android";

  onMount(() => startDash(isAndroid() ? androidTransport() : webTransport()));
</script>

<main class="web">
  <Dashboards />
</main>

<style>
  .web {
    height: 100%;
    display: flex;
  }
</style>
