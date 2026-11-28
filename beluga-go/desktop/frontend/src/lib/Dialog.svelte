<script lang="ts">
  // A modal built on <dialog>: the browser traps focus, Escape closes it, and screen readers announce it.
  import { onDestroy, onMount, type Snippet } from "svelte";
  import Icon from "./Icon.svelte";
  import { afterExit } from "./motion";

  interface Props {
    title: string;
    /** Two columns of content: a wider dialog of a steady height. */
    wide?: boolean;
    onclose: () => void;
    children: Snippet;
    actions?: Snippet;
  }
  let { title, wide = false, onclose, children, actions }: Props = $props();
  let dlg: HTMLDialogElement | undefined = $state();
  const id = `dlg-${Math.random().toString(36).slice(2)}`;

  onMount(() => dlg?.showModal());

  /** Every way out (×, Escape, a "Not now" button) goes through the same close. */
  export function close() {
    dlg?.close();
  }
  let cancel = () => {};
  const closed = () => (cancel = afterExit(onclose));
  onDestroy(() => cancel());
</script>

<dialog bind:this={dlg} class="dialog" class:wide aria-labelledby={id} onclose={closed}>
  <header class="dialog-head">
    <h2 {id}>{title}</h2>
    <button class="icon-btn" type="button" aria-label="Close" onclick={close}><Icon name="close" /></button>
  </header>
  <div class="dialog-body">{@render children()}</div>
  {#if actions}<footer class="dialog-actions">{@render actions()}</footer>{/if}
</dialog>
