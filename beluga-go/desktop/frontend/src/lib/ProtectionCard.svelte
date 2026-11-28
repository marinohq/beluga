<script lang="ts">
  // Settings > Protection: one state in plain words, one action. Turning it on for an existing install is confirmed
  // first, and the outcome says only what the node reported.
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import searching from "../../../../../assets/emotes/belu-searching.svg";
  import sleeping from "../../../../../assets/emotes/belu-sleeping.svg";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import thinking from "../../../../../assets/emotes/belu-thinking.svg";
  import { cardText, type Protection, type ProtectionActions } from "./protection";

  interface Props {
    protection: Protection;
    actions: ProtectionActions;
    onchanged?: (p: Protection) => void;
  }
  let { protection, actions, onchanged = () => {} }: Props = $props();
  let step: "idle" | "confirm" | "passphrase" | "working" | "done" | "failed" | "back-in" | "code" = $state("idle");
  let passphrase = $state("");
  let repeat = $state("");
  let message = $state("");
  let unchanged = $state(false);
  let code = $state("");

  const text = $derived(cardText(protection));
  const available = $derived(
    text.action === "protect" ? !!actions.protect : text.action === "recovery" ? !!actions.saveRecovery : text.action === "back-in",
  );
  const emotes = { confirm: thinking, passphrase: thinking, working: searching, done: singing, failed: sad, "back-in": thinking, code: singing };
  const emote = $derived(step === "idle" ? (text.tone === "ok" ? sleeping : thinking) : emotes[step]);

  async function act() {
    if (text.action === "protect") step = "confirm";
    else if (text.action === "back-in") step = step === "back-in" ? "idle" : "back-in";
    else await recovery();
  }

  async function protect() {
    const p = step === "passphrase" ? passphrase : undefined;
    step = "working";
    try {
      const r = await actions.protect!(p);
      if (r.ok) {
        onchanged(r.protection);
        step = "done";
      } else if ("needsPassphrase" in r) {
        step = "passphrase";
      } else {
        message = r.message;
        unchanged = r.unchanged;
        step = "failed";
      }
    } catch (e) {
      // The app couldn't tell what happened, so nothing is claimed about it.
      message = e && typeof e === "object" && "message" in e ? String(e.message) : String(e);
      unchanged = false;
      step = "failed";
    }
    passphrase = repeat = "";
  }

  async function recovery() {
    try {
      const r = await actions.saveRecovery!();
      if (!r) return;
      code = r.code;
      step = "code";
    } catch (e) {
      message = e && typeof e === "object" && "message" in e ? String(e.message) : String(e);
      unchanged = false;
      step = "failed";
    }
  }
</script>

<section class="setting" aria-labelledby="set-protect">
  <h3 id="set-protect">Protection</h3>
  <div class="protect">
    <img class="emote" src={emote} alt="" />
    <div class="protect-main" aria-live="polite">
      {#if step === "confirm"}
        <p><strong>Protect this computer?</strong></p>
        <p class="small">Beluga locks the messages and contacts that are already here, so a copy of the files can't be read. You keep chatting as before. It can take a minute; leave Beluga open until it says it is done.</p>
        <div class="protect-actions">
          <button type="button" class="primary" onclick={protect}>Protect now</button>
          <button type="button" onclick={() => (step = "idle")}>Not now</button>
        </div>
      {:else if step === "passphrase"}
        <p><strong>Choose a passphrase</strong></p>
        <p class="small">This computer can't keep the key for you, so Beluga will ask for a passphrase. A few words you will remember work best. Nobody can reset it.</p>
        <form class="protect-form" onsubmit={(e) => { e.preventDefault(); protect(); }}>
          <label>Passphrase <input type="password" autocomplete="new-password" bind:value={passphrase} /></label>
          <label>Again <input type="password" autocomplete="new-password" bind:value={repeat} /></label>
          {#if repeat && repeat !== passphrase}<p class="error small">They don't match yet.</p>{/if}
          <div class="protect-actions">
            <button type="submit" class="primary" disabled={passphrase.length < 8 || passphrase !== repeat}>Protect now</button>
            <button type="button" onclick={() => { step = "idle"; passphrase = repeat = ""; }}>Not now</button>
          </div>
        </form>
      {:else if step === "working"}
        <p><strong>Locking your messages…</strong></p>
        <progress aria-label="Protecting this computer"></progress>
        <p class="small muted">Leave Beluga open.</p>
      {:else if step === "done"}
        <p><strong>Done.</strong> Your messages are locked on this computer.</p>
        <div class="protect-actions"><button type="button" onclick={() => (step = "idle")}>OK</button></div>
      {:else if step === "failed"}
        <p class="error"><strong>That didn't work.</strong>{unchanged ? " Nothing changed." : ""}</p>
        <p class="small">{message}</p>
        <div class="protect-actions"><button type="button" onclick={() => (step = "idle")}>OK</button></div>
      {:else if step === "code"}
        <p><strong>Recovery file saved.</strong> Write this code down and keep it somewhere else. The file opens only with it, and it isn't shown again.</p>
        <p class="recovery-code">{code}</p>
        <div class="protect-actions"><button type="button" onclick={() => { step = "idle"; code = ""; }}>I wrote it down</button></div>
      {:else}
        <p><strong class:ok-text={text.tone === "ok"} class:error={text.tone === "warn"}>{text.title}</strong></p>
        <p class="small">{text.body}</p>
        {#if step === "back-in"}
          <ul class="small">
            <li>If you use more than one account on this computer, log in to the one where you set Beluga up.</li>
            <li>If you saved a recovery file, restore it with its code: your contacts and messages come back.</li>
            <li>With neither, you can start again, and your friends invite you as a new contact.</li>
          </ul>
        {/if}
        {#if available}
          <div class="protect-actions">
            <button type="button" class:primary={text.action === "protect"} aria-expanded={text.action === "back-in" ? step === "back-in" : undefined} onclick={act}>{text.label}</button>
          </div>
        {/if}
      {/if}
    </div>
  </div>
</section>
