<script lang="ts">
  // Plan §2 (Signal, SOUPS 2024): make the comparison concrete. Compare in person or on a call, have the friend read
  // their digits aloud, and never call a mismatch "an attack": just don't mark it.
  import { onMount } from "svelte";
  import Dialog from "./Dialog.svelte";
  import * as node from "./node";
  import type { Contact } from "./chat";

  let { contact, onclose, onchanged }: { contact: Contact; onclose: () => void; onchanged: (c: Contact) => void } =
    $props();
  let sf: node.Safety | null = $state(null);
  let error = $state("");
  let busy = $state(false);

  onMount(() => {
    node.safety(contact.short).then((s) => (sf = s)).catch((e) => (error = node.errorText(e)));
  });

  async function mark(v: boolean) {
    busy = true;
    try {
      const c = await node.setVerified(contact.short, v);
      onchanged(c);
      if (sf) sf = { ...sf, verified: c.verified };
    } catch (e) {
      error = node.errorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog title="Verify {contact.name || contact.short}" {onclose}>
  {#if error}
    <p class="error" role="alert">{error}</p>
  {:else if !sf}
    <p class="muted">Loading…</p>
  {:else}
    <p>
      You and {contact.name || "your friend"} see the same 60-digit number. Compare it <strong>in person or on a
      call</strong>: ask them to read <strong>their</strong> digits aloud while you check yours.
    </p>
    <ol class="safety" aria-label="Safety number">
      {#each sf.groups as g, i (i)}<li>{g}</li>{/each}
    </ol>
    <p class="muted small">The number never changes for this contact. If it doesn't match, don't mark them verified, and ask for a new invite in person.</p>
    <div class="dialog-actions">
      {#if sf.verified}
        <span class="verified-note">✓ Verified</span>
        <button type="button" onclick={() => mark(false)} disabled={busy}>Remove verification</button>
      {:else}
        <button type="button" onclick={onclose}>Not now</button>
        <button type="button" class="primary" onclick={() => mark(true)} disabled={busy}>The numbers match</button>
      {/if}
    </div>
  {/if}
</Dialog>
