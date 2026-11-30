<script lang="ts">
  // The one-time code of a recovery file. It stays until "I wrote it down": Escape, a click outside and everything
  // behind it do nothing, because the code can't be shown again.
  import { onMount } from "svelte";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import Dialog from "./Dialog.svelte";
  import * as node from "./node";
  import { words } from "./protection";

  let { code, onwritten, onleave }: { code: string; onwritten: () => void; onleave?: () => void } = $props();
  let dialog: Dialog | undefined = $state();
  let shown: HTMLElement | undefined = $state();
  let copied: "no" | "yes" | "failed" = $state("no");
  let held = $state(false);

  // On the code, not on a button: a key still held down from the last dialog must not answer this one.
  onMount(() => shown?.focus());

  async function copy() {
    copied = (await node.copySecret(code)) ? "yes" : "failed";
  }
</script>

<Dialog title="Your recovery code" hold onheld={() => (held = true)} {onleave} onclose={onwritten} bind:this={dialog}>
  <div class="protect">
    <img class="emote moment" src={singing} alt="" />
    <div class="protect-main">
      <p>{words.code}</p>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (it takes the keyboard when the dialog opens) -->
      <p class="recovery-code" tabindex="0" role="group" aria-label="Recovery code" bind:this={shown}>{code}</p>
      <p class="muted small">{words.codeHolds}</p>
      {#if held}<p class="error small" role="alert">Write the code down first, then press “I wrote it down”.</p>{/if}
      <div class="protect-actions">
        <button type="button" class="primary" onclick={() => dialog?.finish()}>I wrote it down</button>
        <button type="button" onclick={copy}>{copied === "yes" ? "Copied" : "Copy"}</button>
      </div>
      <p class="muted small">{words.copied}</p>
      {#if copied === "failed"}<p class="error small" role="alert">Couldn't copy. Click the code, then press Ctrl+C.</p>{/if}
    </div>
  </div>
</Dialog>
