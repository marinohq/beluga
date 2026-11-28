<script lang="ts">
  // One gentle reminder, once (showBackupNudge). It never blocks anything and never comes back after "Not now".
  import thinking from "../../../../../assets/emotes/belu-thinking.svg";

  let { onsave, ondismiss }: { onsave: () => void; ondismiss: () => void } = $props();
</script>

<aside class="nudge" aria-label="Recovery file">
  <img class="small-emote" src={thinking} alt="" />
  <p><strong>Save a recovery file.</strong> If this computer is lost or reset, the file brings you back.</p>
  <button type="button" class="primary" onclick={onsave}>Save</button>
  <button type="button" onclick={ondismiss}>Not now</button>
</aside>
