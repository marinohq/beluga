<script lang="ts">
  // "A newer Beluga is out": what changed and where to get it. It never installs anything by itself.
  import party from "../../../../../assets/emotes/belu-party.svg";
  import { noteLines, type Update } from "./update";

  interface Props {
    update: Update;
    onget: () => void;
    ondismiss: () => void;
  }
  let { update, onget, ondismiss }: Props = $props();
  let open = $state(false);
  const lines = $derived(noteLines(update.notes));
</script>

<aside class="nudge" aria-label="Update">
  <img class="small-emote" src={party} alt="" />
  <div class="update-text">
    <p><strong>Beluga {update.latest} is out.</strong> You have {update.current}.</p>
    {#if open && lines.length}
      <ul class="update-notes">
        {#each lines as line, i (i)}<li>{line}</li>{/each}
      </ul>
    {/if}
  </div>
  <span class="nudge-actions">
    <button type="button" class="primary" onclick={onget}>Get it</button>
    {#if lines.length}<button type="button" aria-expanded={open} onclick={() => (open = !open)}>{open ? "Hide" : "What's new"}</button>{/if}
    <button type="button" onclick={ondismiss}>Not now</button>
  </span>
</aside>

<style>
  .update-text {
    flex: 1;
    min-width: 0;
  }
  .update-notes {
    margin: 0.4rem 0 0;
    padding: 0;
    list-style: none;
    max-height: 12rem;
    overflow-y: auto;
    white-space: pre-wrap;
    font-size: 0.9em;
  }
</style>
