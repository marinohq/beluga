<script lang="ts">
  // One gentle reminder, once (showBackupNudge). It never blocks anything and never comes back after "Not now".
  import thinking from "../../../../../assets/emotes/belu-thinking.svg";
  import { words } from "./protection";

  interface Props {
    /** The last file's code was never confirmed (showCodeReminder): also offers "I have the code". */
    reminder?: boolean;
    busy?: boolean;
    onsave: () => void;
    onhave?: () => void;
    ondismiss: () => void;
  }
  let { reminder = false, busy = false, onsave, onhave = () => {}, ondismiss }: Props = $props();
</script>

<aside class="nudge" aria-label="Recovery file">
  <img class="small-emote" src={thinking} alt="" />
  {#if reminder}
    <p><strong>Save a new recovery file.</strong> {words.reminder}</p>
  {:else}
    <p><strong>Save a recovery file.</strong> {words.nudge}</p>
  {/if}
  <span class="nudge-actions">
    <button type="button" class="primary" disabled={busy} onclick={onsave}>{reminder ? "Save a new one" : "Save recovery file"}</button>
    {#if reminder}<button type="button" disabled={busy} onclick={onhave}>I have the code</button>{/if}
    <button type="button" disabled={busy} onclick={ondismiss}>Not now</button>
  </span>
</aside>
