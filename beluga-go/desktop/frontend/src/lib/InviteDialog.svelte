<script lang="ts">
  import { onMount } from "svelte";
  import Dialog from "./Dialog.svelte";
  import * as node from "./node";

  let { onclose }: { onclose: () => void } = $props();
  let inv: node.Invite | null = $state(null);
  let error = $state("");
  let copied = $state(false);
  const until = new Intl.DateTimeFormat(undefined, { weekday: "long", hour: "numeric", minute: "2-digit" });

  onMount(() => {
    node.createInvite().then((i) => (inv = i)).catch((e) => (error = node.errorText(e)));
  });

  async function copy() {
    if (!inv) return;
    try {
      await node.copy(inv.uri);
      copied = true;
    } catch (e) {
      error = node.errorText(e);
    }
  }
</script>

<Dialog title="Invite a friend" {onclose}>
  {#if error}
    <p class="error" role="alert">{error}</p>
  {:else if !inv}
    <p class="muted">Making an invite…</p>
  {:else}
    <p>Send this link to <strong>one</strong> person, or let them scan the code. It works once, until {until.format(new Date(inv.expires_at_ms))}.</p>
    <div class="invite">
      <img class="qr" src={inv.qr} alt="QR code of the invite link" />
      <div class="invite-link">
        <label for="invite-uri">Invite link</label>
        <textarea id="invite-uri" readonly rows="5" value={inv.uri} onfocus={(e) => e.currentTarget.select()}></textarea>
        <button type="button" class="primary" onclick={copy}>{copied ? "Copied" : "Copy link"}</button>
        <p class="muted small">Send it in a way only your friend sees (a message or e-mail to them). Anyone holding the link can add you until it is used.</p>
      </div>
    </div>
  {/if}
</Dialog>
