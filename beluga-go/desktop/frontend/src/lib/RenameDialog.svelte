<script lang="ts">
  import Dialog from "./Dialog.svelte";
  import * as node from "./node";
  import { displayName, type Contact } from "./chat";

  interface Props {
    contact: Contact;
    onclose: () => void;
    onrenamed: (c: Contact) => void;
  }
  let { contact, onclose, onrenamed }: Props = $props();
  // svelte-ignore state_referenced_locally
  let name = $state(displayName(contact));
  let busy = $state(false);
  let error = $state("");

  async function save(e: Event) {
    e.preventDefault();
    if (busy || !name.trim()) return;
    busy = true;
    error = "";
    try {
      onrenamed(await node.renameContact(contact.short, name));
    } catch (err) {
      error = node.errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog title="Rename {displayName(contact)}" {onclose}>
  <form class="add-form" onsubmit={save}>
    <label for="rename-name">Name</label>
    <!-- svelte-ignore a11y_autofocus -->
    <input id="rename-name" type="text" maxlength="64" bind:value={name} disabled={busy} autocomplete="off" autofocus />
    <p class="muted small">Only you see this name. {displayName(contact)} isn't told.</p>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <div class="dialog-actions">
      <button type="submit" class="primary" disabled={busy || !name.trim()}>Save</button>
    </div>
  </form>
</Dialog>
