<script lang="ts">
  import Dialog from "./Dialog.svelte";
  import * as node from "./node";
  import { displayName, type Contact } from "./chat";

  let { contact, onclose, onremoved }: { contact: Contact; onclose: () => void; onremoved: (short: string) => void } =
    $props();
  let dialog: Dialog | undefined = $state();
  let busy = $state(false);
  let error = $state("");
  const name = $derived(displayName(contact));

  async function remove() {
    busy = true;
    try {
      await node.removeContact(contact.short);
      onremoved(contact.short);
    } catch (e) {
      error = node.errorText(e);
      busy = false;
    }
  }
</script>

<Dialog title="Remove contact?" {onclose} bind:this={dialog}>
  <p>This deletes {name} and your conversation from this computer, including messages still waiting to be sent. {name} can only come back with a new invite.</p>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  <div class="dialog-actions">
    <button type="button" onclick={() => dialog?.close()}>Keep</button>
    <button type="button" class="danger" onclick={remove} disabled={busy}>Remove {name}</button>
  </div>
</Dialog>
