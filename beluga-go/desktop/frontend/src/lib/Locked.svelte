<script lang="ts">
  // The node can't open its data: no contacts and no messages to show, only the way back in (the card of Settings >
  // Protection, on its own).
  import { onMount } from "svelte";
  import ProtectionCard from "./ProtectionCard.svelte";
  import type { Protection } from "./protection";
  import type { ProtectionFlow } from "./protection-flow.svelte";

  let { protection, flow }: { protection: Protection; flow: ProtectionFlow } = $props();
  let root: HTMLElement | undefined = $state();
  onMount(() => root?.querySelector<HTMLElement>("input, button")?.focus());
</script>

<main class="welcome locked" aria-labelledby="locked-title" bind:this={root}>
  <h1 id="locked-title">Welcome back</h1>
  <ProtectionCard {protection} {flow} />
</main>
