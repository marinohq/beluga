<script lang="ts">
  import { tick } from "svelte";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import Transfers from "./Transfers.svelte";
  import { displayName, stateLabel, type Contact, type Message, type Transfer } from "./chat";

  interface Props {
    contact: Contact;
    messages: Message[];
    disabled: boolean;
    onsend: (text: string) => Promise<boolean>;
    onverify?: () => void;
    onremove?: () => void;
    onrename?: () => void;
    transfers?: Transfer[];
    onpick?: () => void;
    onanswer?: (id: string, accept: boolean) => void;
    onshow?: (id: string) => void;
  }
  let {
    contact,
    messages,
    disabled,
    onsend,
    onverify,
    onremove,
    onrename,
    transfers = [],
    onpick = () => {},
    onanswer = () => {},
    onshow = () => {},
  }: Props = $props();
  let draft = $state("");
  let busy = $state(false);
  let log: HTMLElement | undefined = $state();

  const name = $derived(displayName(contact));
  const time = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });

  // Keep the newest message in view when one arrives (or the conversation changes).
  $effect(() => {
    void messages.length;
    void contact.short;
    tick().then(() => {
      if (log) log.scrollTop = log.scrollHeight;
    });
  });

  async function submit(e?: Event) {
    e?.preventDefault();
    const text = draft.trim();
    if (!text || busy) return;
    busy = true;
    if (await onsend(text)) draft = "";
    busy = false;
  }

  function keydown(e: KeyboardEvent) {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) submit(e);
  }
</script>

<!-- Files dropped here go to this contact: the OS gives Go the paths, this element names the contact. -->
<section class="conv" aria-label="Conversation with {name}" data-file-drop-target data-contact={contact.short}>
  <div class="drop-hint" aria-hidden="true">Drop to send to {name}</div>
  <header class="conv-head">
    <h1 class="name-heading">{name}</h1>
    <span class="status">{contact.online ? "Online" : "Offline"}</span>
    <span class="head-actions">
      <button type="button" class:verified={contact.verified} onclick={onverify}>
        {contact.verified ? "✓ Verified" : "Verify"}
      </button>
      <button type="button" onclick={onrename}>Rename</button>
      <button type="button" onclick={onremove}>Remove</button>
    </span>
  </header>
  <ol class="log" role="log" aria-live="polite" bind:this={log}>
    {#each messages as m (m.id)}
      <li class="msg" class:out={m.outgoing}>
        <p class="bubble">{m.text}</p>
        <span class="meta">
          {time.format(new Date(m.sent_at_ms))}{#if m.outgoing}<span class="state" class:pending={m.state === "pending"}> · {stateLabel(m, name)}</span>{/if}
        </span>
      </li>
    {:else}
      <li class="hint"><img class="hint-emote" src={singing} alt="" /> No messages yet. Say hello to {name}.</li>
    {/each}
  </ol>
  <Transfers {transfers} {name} {onanswer} {onshow} />
  <form class="composer" onsubmit={submit}>
    <button type="button" class="attach" onclick={onpick} {disabled} aria-label="Send a file to {name}" title="Send a file (or drop it here)">＋</button>
    <label class="sr" for="draft">Message to {name}</label>
    <textarea id="draft" rows="2" bind:value={draft} onkeydown={keydown} {disabled} placeholder="Write a message"></textarea>
    <button type="submit" disabled={disabled || busy || !draft.trim()}>Send</button>
  </form>
</section>
