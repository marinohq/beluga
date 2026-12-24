<script module lang="ts">
  const open: (() => boolean)[] = [];
  /** Closes every dialog, the one on top first; false when one stays, because something in it isn't saved. */
  export const leaveAll = (): boolean => [...open].reverse().every((leave) => leave());
</script>

<script lang="ts">
  // A modal built on <dialog>: the browser traps focus, Escape closes it, and screen readers announce it.
  import { onDestroy, onMount, type Snippet } from "svelte";
  import Icon from "./Icon.svelte";
  import { afterExit } from "./motion";

  interface Props {
    title: string;
    /** Two columns of content: a wider dialog of a steady height. */
    wide?: boolean;
    /** Asked before the user leaves (×, Escape); false keeps the dialog open. */
    mayclose?: () => boolean;
    /** Nothing but finish() closes it: no ×, and Escape only calls onheld. */
    hold?: boolean;
    onheld?: () => void;
    /** The moment it closes (onclose comes after it has faded out): the place to move focus. */
    onleave?: () => void;
    onclose: () => void;
    children: Snippet;
    actions?: Snippet;
  }
  let { title, wide = false, mayclose = () => true, hold = false, onheld = () => {}, onleave = () => {}, onclose, children, actions }: Props = $props();
  let dlg: HTMLDialogElement | undefined = $state();
  const id = `dlg-${Math.random().toString(36).slice(2)}`;

  onMount(() => dlg?.showModal());

  let typed = false; // words, a code or a colour, as opposed to a choice that is saved at once
  function input(e: Event) {
    const el = e.target;
    if (el instanceof HTMLTextAreaElement || (el instanceof HTMLInputElement && !["radio", "checkbox"].includes(el.type))) typed = true;
  }
  onMount(() => {
    const leave = () => {
      if (hold || typed) return false;
      close();
      return !dlg?.open;
    };
    open.push(leave);
    return () => void open.splice(open.indexOf(leave), 1);
  });

  /** Every way out (×, Escape, a "Not now" button) goes through the same close. */
  export function close() {
    if (hold) onheld();
    else if (mayclose()) finish();
  }
  let finished = false;
  /** Closes without asking: the work in it is saved or given up. */
  export function finish() {
    if (!dlg?.open) return;
    finished = true;
    dlg.close();
    onleave(); // now: the close event comes a moment later
  }
  function cancelled(e: Event) {
    e.preventDefault();
    close();
  }
  // A second Escape closes a dialog whatever its cancel event says, so the key itself is taken.
  function keydown(e: KeyboardEvent) {
    if (e.key !== "Escape" || e.defaultPrevented) return;
    e.preventDefault();
    close();
  }
  let cancel = () => {};
  function closed() {
    // A browser may close a dialog on its own (a second Escape, a form): not one that has to hold.
    if (hold && !finished) return dlg?.showModal();
    cancel = afterExit(onclose);
  }
  onDestroy(() => cancel());
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} class="dialog" class:wide aria-labelledby={id} oncancel={cancelled} oninput={input} onkeydown={keydown} onclose={closed}>
  <header class="dialog-head">
    <h2 {id}>{title}</h2>
    {#if !hold}<button class="icon-btn" type="button" aria-label="Close" onclick={close}><Icon name="close" /></button>{/if}
  </header>
  <div class="dialog-body">{@render children()}</div>
  {#if actions}<footer class="dialog-actions">{@render actions()}</footer>{/if}
</dialog>
