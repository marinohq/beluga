<script lang="ts">
  import searching from "../../../../../assets/emotes/belu-searching.svg";
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import Dialog from "./Dialog.svelte";
  import * as node from "./node";
  import type { Contact } from "./chat";

  let { onclose, onadded, onwaiting }: { onclose: () => void; onadded: (c: Contact) => void; onwaiting: () => void } = $props();
  let uri = $state("");
  let name = $state("");
  let busy = $state(false);
  let error = $state("");
  let waiting = $state(false);

  async function add(e: Event) {
    e.preventDefault();
    if (busy || !uri.trim()) return;
    busy = true;
    error = "";
    try {
      const r = await node.addContact(uri, name);
      if (r.contact) onadded(r.contact);
      else if (r.waiting) waiting = true;
    } catch (err) {
      error = node.errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog title="Add a friend" {onclose}>
  <form class="add-form" onsubmit={add}>
    <label for="add-uri">Invite link from your friend</label>
    <textarea id="add-uri" rows="4" bind:value={uri} disabled={busy || waiting} placeholder="beluga://invite/…" required></textarea>
    <label for="add-name">Name for them <span class="muted">(optional; else the name they chose)</span></label>
    <input id="add-name" type="text" maxlength="64" bind:value={name} disabled={busy || waiting} autocomplete="off" />
    <div class="status-line" aria-live="polite">
      {#if busy}
        <img class="emote" src={searching} alt="" />
        <span>Looking for your friend. This can take a minute when they're on another network.</span>
      {:else if waiting}
        <img class="emote" src={searching} alt="" />
        <span>Your friend's Beluga didn't answer yet. Beluga keeps trying until the invite expires, and they show up in your list when it works. You can close this.</span>
      {:else if error}
        <img class="emote" src={sad} alt="" />
        <span class="error" role="alert">{error}</span>
      {/if}
    </div>
    <div class="dialog-actions">
      {#if waiting}
        <button type="button" class="primary" onclick={onwaiting}>OK</button>
      {:else}
        <button type="submit" class="primary" disabled={busy || !uri.trim()}>{busy ? "Adding…" : "Add"}</button>
      {/if}
    </div>
  </form>
</Dialog>
