<script lang="ts">
  // What "Protect this computer" is doing, or how it ended, while no card shows it.
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import searching from "../../../../../assets/emotes/belu-searching.svg";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import thinking from "../../../../../assets/emotes/belu-thinking.svg";
  import { words } from "./protection";
  import type { ProtectionFlow } from "./protection-flow.svelte";

  let { flow, onopen }: { flow: ProtectionFlow; onopen: () => void } = $props();
</script>

<aside class="nudge" aria-label="Protection" aria-live="polite">
  {#if flow.step === "working"}
    <img class="small-emote" src={searching} alt="" />
    <p><strong>Locking your messages…</strong> Leave Beluga open.</p>
  {:else if flow.step === "done"}
    <img class="small-emote moment" src={singing} alt="" />
    <p><strong>Done.</strong> {words.done}</p>
    <span class="nudge-actions">
      <button type="button" onclick={() => flow.leave()}>OK</button>
    </span>
  {:else if flow.step === "passphrase"}
    <img class="small-emote" src={thinking} alt="" />
    <p>This computer can't keep the key for you. Choose a passphrase to protect it.</p>
    <span class="nudge-actions">
      <button type="button" class="primary" onclick={onopen}>Choose one</button>
      <button type="button" onclick={() => flow.leave()}>Not now</button>
    </span>
  {:else}
    <img class="small-emote" src={sad} alt="" />
    <p><strong>That didn't work.</strong> {flow.message}</p>
    <span class="nudge-actions">
      <button type="button" class="primary" onclick={onopen}>Details</button>
      <button type="button" onclick={() => flow.leave()}>OK</button>
    </span>
  {/if}
</aside>
