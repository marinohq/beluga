<script lang="ts">
  // The node can't open its data: no contacts and no messages to show, only the way back in (the card of Settings >
  // Protection, on its own).
  import { onMount } from "svelte";
  import key from "../../../../../assets/emotes/belu-key.svg";
  import lock from "../../../../../assets/emotes/belu-lock.svg";
  import SeaScene from "./SeaScene.svelte";
  import ProtectionCard from "./ProtectionCard.svelte";
  import type { Protection } from "./protection";
  import type { ProtectionFlow } from "./protection-flow.svelte";

  let { protection, flow }: { protection: Protection; flow: ProtectionFlow } = $props();
  let root: HTMLElement | undefined = $state();
  onMount(() => root?.querySelector<HTMLElement>("input, button")?.focus());
</script>

<main class="split locked" aria-labelledby="locked-title" bind:this={root}>
  <SeaScene balu={flow.step === "opening" ? key : lock} />
  <div class="split-main">
    <h1 id="locked-title" class="display">Welcome back</h1>
    <ProtectionCard {protection} {flow} />
  </div>
</main>
