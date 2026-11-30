<script lang="ts">
  import { onMount } from "svelte";
  import Dialog from "./Dialog.svelte";
  import { stamp } from "./log";
  import * as node from "./node";

  let { onclose }: { onclose: () => void } = $props();
  let inv: node.Invite | null = $state(null);
  let error = $state("");
  let copied: "no" | "yes" | "failed" = $state("no");
  const until = new Intl.DateTimeFormat(undefined, { weekday: "long", hour: "numeric", minute: "2-digit" });

  onMount(() => {
    node.createInvite().then((i) => (inv = i)).catch((e) => (error = node.errorText(e)));
  });

  async function copy() {
    if (inv) copied = (await node.copy(inv.uri)) ? "yes" : "failed";
  }
</script>

<Dialog title="Invite a friend" {onclose}>
  {#if error}
    <p class="error" role="alert">{error}</p>
  {:else if !inv}
    <p class="muted">Making an invite…</p>
  {:else}
    <p>Send this link to <strong>one</strong> person, or let them scan the code. It works once{stamp(until, inv.expires_at_ms) && `, until ${stamp(until, inv.expires_at_ms)}`}.</p>
    <div class="invite">
      <img class="qr" src={inv.qr} alt="QR code of the invite link" />
      <div class="invite-link">
        <label for="invite-uri">Invite link</label>
        <textarea id="invite-uri" readonly rows="5" value={inv.uri} onfocus={(e) => e.currentTarget.select()}></textarea>
        <button type="button" class="primary" onclick={copy}>{copied === "yes" ? "Copied" : "Copy link"}</button>
        {#if copied === "failed"}
          <p class="error small" role="alert">Couldn't copy. Click the link, then press Ctrl+C.</p>
        {/if}
        <p class="muted small">Send it in a way only your friend sees (a message or e-mail to them). Anyone holding the link can add you until it is used.</p>
      </div>
    </div>
  {/if}
</Dialog>
