<script lang="ts">
  // First run (G4): a name, then a first friend. Two short steps, both skippable; nothing here needs a key or an
  // address. Shown once (settings.onboarded), never to someone who already has contacts.
  import { onMount } from "svelte";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import signal from "../../../../../assets/emotes/belu-signal.svg";
  import SeaScene from "./SeaScene.svelte";
  import * as node from "./node";

  interface Props {
    name: string;
    /** One calm line about protection, only when the node reports it; "" shows nothing. */
    protection?: string;
    /** The computer isn't protected and can be. */
    onprotect?: () => void;
    onnamed: (info: node.Info) => void;
    /** Finished: "invite" or "add" opens that dialog next, "later" just shows the app. */
    ondone: (next: "invite" | "add" | "later") => void;
  }
  let { name, protection = "", onprotect, onnamed, ondone }: Props = $props();
  let step: 1 | 2 = $state(1);
  // svelte-ignore state_referenced_locally
  let draft = $state(name);
  let busy = $state(false);
  let error = $state("");
  let input: HTMLInputElement | undefined = $state();
  let heading2: HTMLHeadingElement | undefined = $state();

  onMount(() => input?.focus());

  async function saveName(e: Event) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    error = "";
    try {
      onnamed(await node.setName(draft));
      step = 2;
      queueMicrotask(() => heading2?.focus());
    } catch (err) {
      error = node.errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<main class="split welcome" aria-labelledby="welcome-title">
  <SeaScene balu={step === 1 ? singing : signal} />
  <div class="split-main">
  {#if step === 1}
    <h1 id="welcome-title">Welcome to Beluga</h1>
    <p>Chat and share files with people you know, straight from your computer to theirs. No account, no phone number, no company in the middle.</p>
    <form class="welcome-form" onsubmit={saveName}>
      <label for="welcome-name">What should your friends call you?</label>
      <input id="welcome-name" type="text" maxlength="64" autocomplete="nickname" bind:value={draft} bind:this={input} disabled={busy} />
      <p class="muted small">Friends see this name when they add you. You can change it later in Settings.</p>
      {#if protection}
        <p class="small welcome-protect"><span>{protection}</span>{#if onprotect}<button type="button" onclick={onprotect}>Protect this computer</button><span class="muted">Takes a few seconds.</span>{/if}</p>
      {/if}
      {#if error}<p class="error" role="alert">{error}</p>{/if}
      <div class="empty-actions">
        <button type="submit" class="primary" disabled={busy || !draft.trim()}>Continue</button>
        <button type="button" onclick={() => ondone("later")}>Skip</button>
      </div>
    </form>
  {:else}
    <h1 id="welcome-title" tabindex="-1" bind:this={heading2}>Add your first friend</h1>
    <p>Beluga has no directory to search. You connect with an invite link: send yours, or use one a friend sent you. Each link works once.</p>
    <div class="empty-actions">
      <button type="button" class="primary" onclick={() => ondone("invite")}>Invite a friend</button>
      <button type="button" onclick={() => ondone("add")}>I have a link</button>
      <button type="button" onclick={() => ondone("later")}>Later</button>
    </div>
  {/if}
  </div>
</main>
