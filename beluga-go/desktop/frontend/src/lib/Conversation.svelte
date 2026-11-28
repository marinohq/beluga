<script lang="ts">
  import { tick } from "svelte";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import ImageViewer from "./ImageViewer.svelte";
  import Transfers from "./Transfers.svelte";
  import { formatSize, percent } from "./format";
  import { displayName, mediaURL, stateLabel, type Contact, type Message, type Transfer } from "./chat";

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
    progress?: (m: Message) => Transfer | undefined;
    onretry?: (m: Message) => void;
    onshowfile?: (m: Message) => void;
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
    progress = () => undefined,
    onretry = () => {},
    onshowfile = () => {},
  }: Props = $props();
  let viewing: Message | null = $state(null);
  // Pictures that failed to load (gone from disk, or not what they claimed) fall back to a file bubble.
  let broken: Record<string, boolean> = $state({});

  function ext(name: string): string {
    const i = name.lastIndexOf(".");
    const e = i > 0 ? name.slice(i + 1) : "";
    return e.length > 0 && e.length <= 4 ? e.toUpperCase() : "FILE";
  }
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
      <li class="msg" class:out={m.outgoing} class:failed={m.state === "failed"}>
        {#if m.file}
          {@const f = m.file}
          {@const t = progress(m)}
          {#if f.image && !broken[m.id]}
            <button type="button" class="pic" onclick={() => (viewing = m)} aria-label="Picture {f.name}, {formatSize(f.size)}. Open.">
              <img src={mediaURL(m)} alt="" loading="lazy" decoding="async" onerror={() => (broken = { ...broken, [m.id]: true })} />
            </button>
          {:else}
            <div class="bubble file-bubble">
              <span class="file-icon" aria-hidden="true">{ext(f.name)}</span>
              <span class="file-main">
                <span class="file-name" title={f.name}>{f.name}</span>
                <span class="file-meta">{formatSize(f.size)}</span>
              </span>
            </div>
          {/if}
          {#if t && t.status === "active"}
            <progress class="file-progress" max="100" value={percent(t.done, t.size)} aria-label="{f.name}: {percent(t.done, t.size)}%"></progress>
          {/if}
          <span class="meta">
            {#if m.state === "failed"}<img class="small-emote" src={sad} alt="" />{/if}
            {time.format(new Date(m.sent_at_ms))}{#if m.outgoing}<span class="state"> · {t && t.status === "active" ? `Sending · ${formatSize(t.done)} of ${formatSize(t.size)}` : stateLabel(m, name)}</span>{/if}
            {#if m.state === "failed" && m.outgoing}<button type="button" class="link-btn" onclick={() => onretry(m)}>Retry</button>{/if}
            {#if m.state === "waiting" && m.outgoing}<button type="button" class="link-btn" onclick={() => onretry(m)} title="It goes by itself when {name} is back">Try now</button>{/if}
            {#if m.state === "delivered" || m.state === "received"}<button type="button" class="link-btn" onclick={() => onshowfile(m)}>Show in folder</button>{/if}
          </span>
        {:else}
          <p class="bubble">{m.text}</p>
          <span class="meta">
            {time.format(new Date(m.sent_at_ms))}{#if m.outgoing}<span class="state" class:pending={m.state === "pending"}> · {stateLabel(m, name)}</span>{/if}
          </span>
        {/if}
      </li>
    {:else}
      <li class="hint"><img class="hint-emote" src={singing} alt="" /> No messages yet. Say hello to {name}.</li>
    {/each}
  </ol>
  <Transfers {transfers} {name} {onanswer} {onshow} />
  {#if viewing?.file}
    {@const v = viewing}
    <ImageViewer
      src={mediaURL(v)}
      name={v.file?.name ?? ""}
      caption={time.format(new Date(v.sent_at_ms))}
      onclose={() => (viewing = null)}
      onshow={() => onshowfile(v)}
    />
  {/if}
  <form class="composer" onsubmit={submit}>
    <button type="button" class="attach" onclick={onpick} {disabled} aria-label="Send a file to {name}" title="Send a file (or drop it here)">＋</button>
    <label class="sr" for="draft">Message to {name}</label>
    <textarea id="draft" rows="2" bind:value={draft} onkeydown={keydown} {disabled} placeholder="Write a message"></textarea>
    <button type="submit" disabled={disabled || busy || !draft.trim()}>Send</button>
  </form>
</section>
