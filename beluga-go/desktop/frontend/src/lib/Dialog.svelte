<script lang="ts">
  // A modal built on <dialog>: the browser traps focus, Escape closes it, and screen readers announce it.
  import { onMount, type Snippet } from "svelte";

  interface Props {
    title: string;
    onclose: () => void;
    children: Snippet;
    actions?: Snippet;
  }
  let { title, onclose, children, actions }: Props = $props();
  let dlg: HTMLDialogElement | undefined = $state();
  const id = `dlg-${Math.random().toString(36).slice(2)}`;

  onMount(() => dlg?.showModal());
</script>

<dialog bind:this={dlg} class="dialog" aria-labelledby={id} onclose={onclose}>
  <header class="dialog-head">
    <h2 {id}>{title}</h2>
    <button class="icon-btn" type="button" aria-label="Close" onclick={() => dlg?.close()}>×</button>
  </header>
  <div class="dialog-body">{@render children()}</div>
  {#if actions}<footer class="dialog-actions">{@render actions()}</footer>{/if}
</dialog>
