<script lang="ts">
  // Settings > Protection: one state in plain words, one action. Turning it on for an existing install is confirmed
  // first, and the outcome says only what the node reported. The flow itself belongs to the app (protection-flow).
  import { tick, untrack } from "svelte";
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import searching from "../../../../../assets/emotes/belu-searching.svg";
  import sleeping from "../../../../../assets/emotes/belu-sleeping.svg";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import thinking from "../../../../../assets/emotes/belu-thinking.svg";
  import { cardText, words, type Protection } from "./protection";
  import type { ProtectionFlow } from "./protection-flow.svelte";

  let { protection, flow }: { protection: Protection; flow: ProtectionFlow } = $props();

  const text = $derived(cardText(protection));
  const available = $derived(
    text.action === "protect" ? !!flow.actions.protect : text.action === "recovery" ? !!flow.actions.saveRecovery : text.action === "back-in",
  );
  const emotes = { confirm: thinking, passphrase: thinking, working: searching, saving: searching, opening: searching, done: singing, failed: sad, "back-in": thinking, code: singing };
  const emote = $derived(flow.step === "idle" ? (text.tone === "ok" ? sleeping : thinking) : emotes[flow.step]);

  $effect(() => untrack(() => flow.watch()));

  function act() {
    if (text.action === "protect") flow.ask();
    else if (text.action === "back-in") flow.help();
    else flow.recovery();
  }

  // A step takes the button that was used away: the keyboard goes on in the next one.
  let root: HTMLElement | undefined = $state();
  let usePassphrase = $state(untrack(() => !!flow.passphrase));
  let passInput: HTMLInputElement | undefined = $state();
  function togglePassphrase() {
    usePassphrase = !usePassphrase;
    flow.message = "";
    if (!usePassphrase) flow.passphrase = "";
    else tick().then(() => passInput?.focus());
  }
  let before = "";
  $effect(() => {
    const step = flow.step;
    const first = before === "";
    before = step;
    if (first || step === "code") return;
    tick().then(() => {
      const at = document.activeElement;
      if (at && at !== document.body && at !== root) return;
      (root?.querySelector<HTMLElement>("input, button:not(:disabled)") ?? root)?.focus();
    });
  });
</script>

{#snippet help()}
  <button type="button" class:primary={text.action === "protect"} aria-expanded={text.action === "back-in" ? flow.step === "back-in" : undefined} onclick={act}>{text.label}</button>
{/snippet}

<section class="setting" aria-label="Protection" tabindex="-1" bind:this={root}>
  <div class="protect">
    {#key emote}<img class="emote moment" src={emote} alt="" />{/key}
    <div class="protect-main" aria-live="polite">
      {#if flow.step === "confirm"}
        <p><strong>Protect this computer?</strong></p>
        <p class="small">{words.confirm}</p>
        <div class="protect-actions">
          <button type="button" class="primary" onclick={() => flow.protect()}>Protect now</button>
          <button type="button" onclick={() => flow.leave()}>Not now</button>
        </div>
      {:else if flow.step === "passphrase"}
        <p><strong>Choose a passphrase</strong></p>
        <p class="small">{words.passphrase}</p>
        <form class="protect-form" onsubmit={(e) => { e.preventDefault(); flow.protect(); }}>
          <label>Passphrase <input type="password" autocomplete="new-password" bind:value={flow.passphrase} /></label>
          <label>Again <input type="password" autocomplete="new-password" bind:value={flow.repeat} /></label>
          {#if flow.repeat && flow.repeat !== flow.passphrase}<p class="error small">They don't match yet.</p>{/if}
          <div class="protect-actions">
            <button type="submit" class="primary" disabled={!flow.ready}>Protect now</button>
            <button type="button" onclick={() => flow.leave()}>Not now</button>
          </div>
        </form>
      {:else if flow.step === "working"}
        <p><strong>Locking your messages…</strong></p>
        <progress aria-label="Protecting this computer"></progress>
        <p class="small muted">Leave Beluga open. You can close this and go on chatting.</p>
      {:else if flow.step === "saving"}
        <p><strong>Saving your recovery file…</strong></p>
        <p class="small muted">Choose where to keep it. A USB stick or another computer is best.</p>
      {:else if flow.step === "opening"}
        <p><strong>Opening your messages…</strong></p>
        <progress aria-label="Opening your messages"></progress>
        <p class="small muted">{words.opening}</p>
      {:else if flow.step === "done"}
        <p><strong>Done.</strong> {words.done}</p>
        <div class="protect-actions"><button type="button" onclick={() => flow.leave()}>OK</button></div>
      {:else if flow.step === "failed"}
        <p class="error"><strong>That didn't work.</strong>{flow.unchanged ? " Nothing changed." : ""}</p>
        <p class="small">{flow.message}</p>
        <div class="protect-actions">
          <button type="button" class="primary" onclick={() => flow.retry()}>Try again</button>
          <button type="button" onclick={() => flow.leave()}>OK</button>
        </div>
      {:else if flow.step === "code"}
        <p><strong>Recovery file saved.</strong></p>
      {:else}
        <p><strong class:ok-text={text.tone === "ok"} class:error={text.tone === "warn"}>{text.title}</strong></p>
        <p class="small">{text.body}</p>
        {#if flow.step === "back-in"}
          <ul class="small">
            <li>This can happen after this computer was reset, or when you use a new account on it.</li>
            <li>If you use more than one account on this computer, log in to the one where you set Beluga up.</li>
            <li>{words.restore}</li>
            <li>With neither, you can start again, and your friends invite you as a new contact.</li>
          </ul>
        {/if}
        {#if protection.state === "key_missing" && flow.actions.unlock}
          <p class="small">{usePassphrase ? words.unlockPassphrase : words.unlock}</p>
          <form class="protect-form" onsubmit={(e) => { e.preventDefault(); flow.unlock(); }}>
            {#if usePassphrase}
              <label>Beluga passphrase <input type="password" autocomplete="current-password" bind:this={passInput} bind:value={flow.passphrase} /></label>
            {/if}
            {#if flow.message}<p class="error small" role="alert">{flow.message}</p>{/if}
            <div class="protect-actions">
              <button type="submit" class="primary">Try again</button>
              <button type="button" aria-expanded={usePassphrase} onclick={togglePassphrase}>I have a passphrase</button>
              {@render help()}
            </div>
          </form>
        {:else if available}
          <div class="protect-actions">
            {@render help()}
            {#if text.action === "protect"}<span class="small muted">Takes a few seconds.</span>{/if}
          </div>
        {/if}
      {/if}
    </div>
  </div>
</section>
