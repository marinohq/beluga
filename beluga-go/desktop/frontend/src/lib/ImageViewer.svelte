<script lang="ts">
  // Full-window picture of a file item. A <dialog>: Escape closes it, focus returns to the bubble that opened it.
  // A click on the backdrop (outside the picture) closes it too. No blur; a short fade and scale in and out.
  import { onDestroy, onMount } from "svelte";
  import Icon from "./Icon.svelte";
  import { afterExit } from "./motion";

  interface Props {
    src: string;
    name: string;
    caption: string;
    onclose: () => void;
    onshow: () => void;
  }
  let { src, name, caption, onclose, onshow }: Props = $props();
  let dlg: HTMLDialogElement | undefined = $state();

  onMount(() => dlg?.showModal());

  function backdrop(e: MouseEvent) {
    if (e.target === dlg) dlg?.close();
  }
  let cancel = () => {};
  const closed = () => (cancel = afterExit(onclose));
  onDestroy(() => cancel());
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} class="viewer" aria-label="Picture: {name}" onclose={closed} onclick={backdrop}>
  <header class="viewer-bar">
    <span class="viewer-title"><strong>{name}</strong> <span>{caption}</span></span>
    <button type="button" onclick={onshow}>Show in folder</button>
    <button type="button" class="viewer-close" aria-label="Close" onclick={() => dlg?.close()}><Icon name="close" /></button>
  </header>
  <img class="viewer-img" {src} alt={name} />
</dialog>
