<script lang="ts">
  import { onMount } from "svelte";
  import Dialog from "./Dialog.svelte";
  import { stamp } from "./log";
  import * as node from "./node";

  let { onclose }: { onclose: () => void } = $props();
  let inv: node.Invite | null = $state(null);
  let error = $state("");
  let copied: "no" | "uri" | "link" | "failed" = $state("no");
  let web = $state(false); // which form the box shows: the one copied last
  const until = new Intl.DateTimeFormat(undefined, { weekday: "long", hour: "numeric", minute: "2-digit" });

  onMount(() => {
    node.createInvite().then((i) => (inv = i)).catch((e) => (error = node.errorText(e)));
  });

  async function copy(form: "uri" | "link") {
    if (!inv) return;
    web = form === "link";
    copied = "no";
    copied = (await node.copy(inv[form])) ? form : "failed";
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
        <textarea id="invite-uri" readonly rows="5" value={web ? inv.link : inv.uri} onfocus={(e) => e.currentTarget.select()}></textarea>
        <button type="button" class="primary" onclick={() => copy("uri")}>{copied === "uri" ? "Copied" : "Copy link"}</button>
        {#if copied === "failed"}
          <p class="error small" role="alert">Couldn't copy. Click the link, then press Ctrl+C.</p>
        {/if}
        <p class="muted small">Send it in a way only your friend sees (a message or e-mail to them). Anyone holding the link can add you until it is used.</p>
        <p class="small">Your friend doesn't have Beluga yet? This one opens a web page that helps them install it.</p>
        <button type="button" onclick={() => copy("link")}>{copied === "link" ? "Copied" : "Copy as a web address"}</button>
      </div>
    </div>
  {/if}
</Dialog>
