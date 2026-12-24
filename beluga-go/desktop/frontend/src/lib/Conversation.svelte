<script lang="ts">
  import { tick, untrack } from "svelte";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import sleeping from "../../../../../assets/emotes/belu-sleeping.svg";
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import Icon from "./Icon.svelte";
  import ImageViewer from "./ImageViewer.svelte";
  import Menu from "./Menu.svelte";
  import Portrait from "./Portrait.svelte";
  import Transfers from "./Transfers.svelte";
  import { formatSize, percent } from "./format";
  import { Composing } from "./composing.svelte";
  import { linkify } from "./links";
  import { pop, pushUp, span } from "./motion";
  import { arrivals, atBottom, rows, stamp } from "./log";
  import {
    QUICK_REACTIONS,
    actionsFor,
    displayName,
    mediaURL,
    preview,
    quoteOf,
    stateGlyph,
    stateLabel,
    waitingNote,
    type Contact,
    type Message,
    type Older,
    type Transfer,
  } from "./chat";

  interface Props {
    contact: Contact;
    messages: Message[];
    disabled: boolean;
    /** The history is in [messages]; until then nothing counts as a new message. */
    loaded?: boolean;
    /** The very first contact was just added: a one-shot hello from Balu. */
    hello?: boolean;
    /** Whether there are messages before these. */
    older?: Older;
    onolder?: () => void;
    /** Sends a text; [replyTo]: the ID of the message it answers, or "". */
    onsend: (text: string, replyTo: string) => Promise<boolean>;
    onreact?: (m: Message, emoji: string) => unknown;
    onedit?: (m: Message, text: string) => Promise<boolean>;
    /** [both]: also at the contact's (only the user's own messages). */
    ondelete?: (m: Message, both: boolean) => unknown;
    /** Outgoing messages up to this Lamport value were read (read receipts on both sides). */
    readUpTo?: number;
    /** The contact's Beluga can't take reactions, edits and deletes. */
    tooOld?: boolean;
    /** The node is gone: nothing is sent until a restart. */
    stopped?: boolean;
    /** Back to the contacts, in a window too narrow for both. [elsewhere]: unread messages of other contacts. */
    onback?: () => void;
    elsewhere?: number;
    composing?: Composing;
    /** Opens a link of a message in the browser. */
    onlink?: (url: string) => unknown;
    onverify?: () => void;
    onremove?: () => void;
    onrename?: () => void;
    transfers?: Transfer[];
    onpick?: () => void;
    onanswer?: (id: string, accept: boolean) => unknown;
    onshow?: (id: string) => void;
    ondismiss?: (id: string) => void;
    progress?: (m: Message) => Transfer | undefined;
    onretry?: (m: Message) => void;
    onshowfile?: (m: Message) => void;
  }
  let {
    contact,
    messages,
    disabled,
    loaded = true,
    hello = false,
    older = "end",
    onolder = () => {},
    onsend,
    onreact = () => {},
    onedit = async () => false,
    ondelete = () => {},
    readUpTo = 0,
    tooOld = false,
    stopped = false,
    onback,
    elsewhere = 0,
    composing = new Composing(),
    onlink = () => {},
    onverify,
    onremove,
    onrename,
    transfers = [],
    onpick = () => {},
    onanswer = () => {},
    onshow = () => {},
    ondismiss = () => {},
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
  // One draft per contact: text written to one person must never be sent to another.
  const { drafts, replying, editing } = $derived(composing);
  const draft = $derived(drafts[contact.short] ?? "");
  let busy = $state(false);
  // What the composer is answering or changing, per contact like the drafts.
  let picking = $state(""); // the message whose reaction picker is open
  const replyTo = $derived(replying[contact.short] ?? "");
  const editId = $derived(editing[contact.short] ?? "");
  const quoteBar = $derived(replyTo ? quoteOf(messages, replyTo) : null);
  let sent = $state(0); // counts sends, so the plane flies once for each
  let log: HTMLElement | undefined = $state(); // scrolls
  let list: HTMLElement | undefined = $state(); // the messages in it
  let live: HTMLElement | undefined = $state(); // around them: says new ones aloud, and leaves the list a list
  let field: HTMLTextAreaElement | undefined = $state();

  const name = $derived(displayName(contact));
  const time = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });
  // A long conversation draws its end first; what is above it is drawn as it is reached, before older pages are asked for.
  const DRAWN = 200;
  let skip = $state(0);
  const layout = $derived(rows(skip ? messages.slice(skip) : messages, Date.now()));
  const waits = $derived(waitingNote(messages, name, contact.online, stopped));

  // What this conversation has shown, to tell a message that just arrived from history.
  let shown: { short: string; ids: string[] | null } = { short: "", ids: null };
  let fresh: Set<string> = $state(new Set());
  let stuck = true; // the log is at (or near) its end
  let lastTop = 0; // last scrollTop seen, to tell user scroll-up from container shrink
  let behind = $state(0); // messages that arrived while reading further up

  $effect.pre(() => {
    const ids = messages.map((m) => m.id);
    const short = contact.short;
    const ready = loaded;
    untrack(() => {
      const opened = shown.short !== short;
      if (opened) lastTop = 0;
      const added = arrivals(opened ? null : shown.ids, messages);
      const last = messages[messages.length - 1];
      const first = shown.ids?.[0];
      const above = !opened && first !== undefined ? ids.indexOf(first) : 0; // older ones that came
      if (opened || !shown.ids) skip = Math.max(0, ids.length - DRAWN);
      else if (above > 0 && skip) skip += above;
      else if (above > 0) keepPlace();
      const grew = !opened && shown.ids !== null && !!last && !shown.ids.includes(last.id);
      // Kept until the conversation changes: a delivery state a moment later must not cut the animation short.
      if (opened) fresh = new Set();
      else if (added.size) fresh = new Set([...fresh, ...added]);
      shown = { short, ids: ready ? ids : null };
      if (opened || (grew && last.outgoing)) stuck = true;
      if (stuck) behind = 0;
      else if (grew) behind += messages.filter((m) => !m.outgoing && added.has(m.id)).length || 1;
      if (stuck) toEnd(grew && added.size > 0 ? span(list) : null);
    });
  });

  /** Scrolls to the end. [before]: the height the messages had, to push them up instead of jumping. */
  function toEnd(before: number | null = null) {
    stuck = true;
    behind = 0;
    tick().then(() => {
      if (!log) return;
      log.scrollTop = log.scrollHeight;
      lastTop = log.scrollTop;
      const grown = before === null ? 0 : span(list) - before;
      if (list && grown > 0 && grown < log.clientHeight) pushUp(list, grown);
    });
  }

  /** Older messages are about to come above: what is being read stays where it is. (WebKit has no scroll anchoring.) */
  function keepPlace() {
    if (!log || stuck) return;
    const box = log;
    const top = box.getBoundingClientRect().top;
    const mark = [...box.querySelectorAll<HTMLElement>(".msg")].find((e) => e.getBoundingClientRect().bottom > top);
    const was = mark?.getBoundingClientRect().top ?? 0;
    // Nothing is read out: these aren't new.
    live?.setAttribute("aria-live", "off");
    tick().then(() => {
      if (mark?.isConnected) {
        box.scrollTop += mark.getBoundingClientRect().top - was;
        lastTop = box.scrollTop;
      }
      setTimeout(() => live?.setAttribute("aria-live", "polite"), 500);
    });
  }
  function above() {
    if (!skip) return onolder();
    keepPlace();
    skip = Math.max(0, skip - DRAWN);
  }
  function more() {
    log?.focus({ preventScroll: true }); // the button moves up, out of view, with what comes in below it
    above();
  }

  // A smaller window or a taller composer keeps the newest message in view.
  $effect(() => {
    if (!log || !window.ResizeObserver) return;
    const box = log;
    const ro = new ResizeObserver(() => {
      if (!stuck) return;
      box.scrollTop = box.scrollHeight;
      lastTop = box.scrollTop;
    });
    ro.observe(box);
    return () => ro.disconnect();
  });

  function scrolled() {
    if (!log) return;
    const top = log.scrollTop;
    // Clear stuck only when scrollTop moved up (user scrolled), not when the scroll box shrank from incoming offers/banners.
    if (atBottom(log)) {
      stuck = true;
      behind = 0;
      lastTop = top;
    } else if (stuck) {
      if (top < lastTop - 1) {
        stuck = false;
        lastTop = top;
      } else if (top > lastTop) {
        lastTop = top;
      }
    } else {
      lastTop = top;
    }
    // Near the top: load the next page before it is reached. After a failure only the button tries again.
    if ((skip || older === "more") && top < log.clientHeight && log.scrollHeight > log.clientHeight) above();
  }

  /** Grows the field with its text, up to the CSS max-height (WebKitGTK has no field-sizing). */
  $effect(() => {
    void draft;
    if (!field || window.CSS?.supports?.("field-sizing", "content")) return;
    field.style.height = "auto";
    field.style.height = `${field.scrollHeight + 2}px`;
  });

  async function submit(e?: Event) {
    e?.preventDefault();
    const short = contact.short;
    const typed = draft;
    const text = typed.trim();
    if (!text || busy) return;
    busy = true;
    const target = editing[short] ? messages.find((m) => m.id === editing[short]) : undefined;
    const answer = replying[short] ?? "";
    // The contact may have changed while this was on its way: clear only the draft it came from, unless edited.
    const ok = target ? await onedit(target, text) : await onsend(text, answer);
    if (ok && !target) sent++;
    if (ok && drafts[short] === typed) {
      drafts[short] = "";
      replying[short] = "";
      editing[short] = "";
    }
    busy = false;
    field?.focus();
  }

  function keydown(e: KeyboardEvent) {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) submit(e);
    else if (e.key === "Escape" && (replyTo || editId)) {
      e.preventDefault();
      cancelCompose();
    }
  }

  function cancelCompose() {
    if (editId) drafts[contact.short] = "";
    replying[contact.short] = "";
    editing[contact.short] = "";
    field?.focus();
  }
  function startReply(m: Message) {
    editing[contact.short] = "";
    replying[contact.short] = m.id;
    field?.focus();
  }
  function startEdit(m: Message) {
    replying[contact.short] = "";
    editing[contact.short] = m.id;
    drafts[contact.short] = m.text;
    field?.focus();
  }
  function pick(m: Message, emoji: string) {
    picking = "";
    // The same emoji again takes it off.
    onreact(m, m.reactions?.mine === emoji ? "" : emoji);
  }
  /** Brings the quoted message into view, if it is drawn. */
  function jump(id: string) {
    const el = list?.querySelector<HTMLElement>(`[data-id="${CSS.escape(id)}"]`);
    if (!el) return;
    el.scrollIntoView({ block: "center", behavior: "smooth" });
    el.classList.add("flash");
    setTimeout(() => el.classList.remove("flash"), 1200);
  }
  // A link is no <a href>: a middle click, a drag or a menu of the webview could load it in this window.
  function linkKey(e: KeyboardEvent, url: string) {
    if (e.key !== "Enter") return;
    e.preventDefault();
    onlink(url);
  }
  function itemsFor(m: Message) {
    const a = actionsFor(m, tooOld);
    return [
      ...(a.reply ? [{ label: "Reply", run: () => startReply(m) }] : []),
      ...(a.react ? [{ label: "React", run: () => (picking = m.id) }] : []),
      ...(a.edit ? [{ label: "Edit", run: () => startEdit(m) }] : []),
      ...(a.deleteBoth ? [{ label: "Delete for both", danger: true, run: () => ondelete(m, true) }] : []),
      { label: "Delete on this computer", danger: true, run: () => ondelete(m, false) },
    ];
  }
</script>

{#snippet words(text: string)}{#each linkify(text) as p, i (i)}{#if p.url}<span
        class="link" role="link" tabindex="0" title="Opens {p.host} in your browser"
        onclick={() => onlink(p.url!)} onkeydown={(e) => linkKey(e, p.url!)}>{p.text}</span>{#if p.odd}<span class="link-host">{" "}(opens {p.host})</span>{/if}{:else}{p.text}{/if}{/each}{/snippet}

{#snippet quoted(q: { who: "you" | "them"; text: string }, id: string)}
  <button type="button" class="quote" onclick={() => jump(id)} aria-label="Reply to {q.who === 'you' ? 'you' : name}: {q.text}">
    <span class="quote-who">{q.who === "you" ? "You" : name}</span>
    <span class="quote-text" dir="auto">{q.text}</span>
  </button>
{/snippet}

{#snippet delivery(label: string)}
  {@const glyph = stateGlyph(label)}
  {#key glyph}{#if glyph}<span class="glyph" in:pop><Icon name={glyph} size="0.95em" /></span>{/if}{/key}{label}
{/snippet}

<!-- Files dropped here go to this contact: the OS gives Go the paths, this element names the contact. -->
<section class="conv" aria-label="Conversation with {name}" data-file-drop-target data-contact={contact.short}>
  <div class="drop-hint" aria-hidden="true">Drop to send to {name}</div>
  <header class="conv-head">
    {#if onback}
      <button type="button" class="icon-btn back-btn" onclick={onback} aria-label="Back to contacts{elsewhere ? `, ${elsewhere} unread` : ''}" title="Back to contacts">
        <Icon name="back" />{#if elsewhere}<span class="badge" aria-hidden="true">{elsewhere > 99 ? "99+" : elsewhere}</span>{/if}
      </button>
    {/if}
    <Portrait short={contact.short} online={contact.online} portrait={contact.portrait} picture={contact.picture} />
    <div class="conv-title">
      <h1 class="name-heading" dir="auto" title={name}>{name}</h1>
      <span class="status">
        <span>{contact.online ? "Online" : "Offline"}{#if !contact.online}<span class="status-more">{" · messages will wait"}</span>{/if}</span>
      </span>
    </div>
    <span class="head-actions">
      <button type="button" class:verified={contact.verified} onclick={onverify}>
        {#if contact.verified}✓ <span class="v-word">Verified</span>{:else}Verify{/if}
      </button>
      <Menu
        label="More"
        items={[
          { label: "Rename", run: () => onrename?.() },
          { label: "Remove", danger: true, run: () => onremove?.() },
        ]}
      />
    </span>
  </header>
  <div class="log-wrap">
  {#key contact.short}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (so the keyboard can scroll it in every webview) -->
  <div class="log-scroll" role="region" aria-label="Messages" tabindex="0" bind:this={log} onscroll={scrolled}>
  <div class="log-clip">
  {#if skip || older !== "end"}
    {@const loading = !skip && older === "loading"}
    <button type="button" class="older" aria-busy={loading} onclick={more}>
      {loading ? "Loading older messages…" : "Show older messages"}
    </button>
  {/if}
  <div class="log-live" role="log" aria-live="polite" bind:this={live}>
  <ol class="log" bind:this={list}>
    {#each layout as row (row.key)}
      {#if row.kind === "day"}
        <li class="day"><span>{row.label}</span></li>
      {:else}
      {@const m = row.m}
      {@const q = m.reply_to ? quoteOf(messages, m.reply_to) : null}
      <li class="msg" data-id={m.id} class:out={m.outgoing} class:cont={row.cont} class:tail={row.last} class:failed={m.state === "failed"} class:arrive={fresh.has(m.id)}>
        {#if q && !m.deleted && (m.file || m.sticker)}{@render quoted(q, m.reply_to ?? "")}{/if}
        <span class="msg-actions">
          <Menu label="Message actions" items={itemsFor(m)} />
        </span>
        {#if picking === m.id}
          <!-- svelte-ignore a11y_no_noninteractive_element_interactions (Escape closes it) -->
          <div class="picker" role="group" aria-label="Pick a reaction" onkeydown={(e) => e.key === "Escape" && (picking = "")}>
            {#each QUICK_REACTIONS as emoji (emoji)}
              <button type="button" class:on={m.reactions?.mine === emoji} aria-pressed={m.reactions?.mine === emoji} onclick={() => pick(m, emoji)}>{emoji}</button>
            {/each}
            <button type="button" class="link-btn" onclick={() => (picking = "")}>Close</button>
          </div>
        {/if}
        {#if m.deleted}
          <p class="bubble deleted">Message deleted</p>
        {:else if m.sticker}
          <p class="bubble sticker" title="Stickers show in a later version">Sticker</p>
        {:else if m.file}
          {@const f = m.file}
          {@const t = progress(m)}
          {#if f.image && !broken[m.id]}
            <button type="button" class="pic" onclick={() => (viewing = m)} aria-label="Picture {f.name}, {formatSize(f.size)}. Open.">
              <img src={mediaURL(m)} alt="" loading="lazy" decoding="async" onload={() => stuck && toEnd()} onerror={() => (broken = { ...broken, [m.id]: true })} />
            </button>
          {:else if f.video && !broken[m.id]}
            <!-- No autoplay and preload="none": nothing is fetched or decoded before the user presses play. A contact's
                 video comes as one file, with no captions to offer. -->
            <!-- svelte-ignore a11y_media_has_caption -->
            <video
              class="vid"
              src={mediaURL(m)}
              controls
              preload="none"
              playsinline
              disablepictureinpicture
              aria-label="Video {f.name}, {formatSize(f.size)}"
              onerror={() => (broken = { ...broken, [m.id]: true })}
            ></video>
          {:else}
            <div class="bubble file-bubble">
              <span class="file-icon" aria-hidden="true">{ext(f.name)}</span>
              <span class="file-main">
                <span class="file-name" dir="auto" title={f.name}>{f.name}</span>
                <span class="file-meta">{formatSize(f.size)}</span>
              </span>
            </div>
          {/if}
          {#if t && t.status === "active"}
            <progress class="file-progress" max="100" value={percent(t.done, t.size)} aria-label="{f.name}: {percent(t.done, t.size)}%"></progress>
          {/if}
          <span class="meta">
            {#if m.state === "failed"}<img class="small-emote" src={sad} alt="" />{/if}
            {stamp(time, m.sent_at_ms)}{#if m.outgoing}<span class="state">{stamp(time, m.sent_at_ms) && " · "}{#if t && t.status === "active"}Sending · {formatSize(t.done)} of {formatSize(t.size)}{:else}{@render delivery(stateLabel(m, name, contact.online))}{/if}</span>{/if}
            {#if m.state === "failed" && m.outgoing}<button type="button" class="link-btn" data-once onclick={() => onretry(m)}>Retry</button>{/if}
            {#if m.state === "waiting" && m.outgoing}<button type="button" class="link-btn" data-once onclick={() => onretry(m)} title="It goes by itself when {name} is back">Try now</button>{/if}
            {#if m.state === "delivered" || m.state === "received"}<button type="button" class="link-btn" onclick={() => onshowfile(m)}>Show in folder</button>{/if}
          </span>
        {:else}
          {#if q}
            <div class="bubble answer">{@render quoted(q, m.reply_to ?? "")}<p dir="auto">{@render words(m.text)}</p></div>
          {:else}
            <p class="bubble" dir="auto">{@render words(m.text)}</p>
          {/if}
        {/if}
        {#if m.reactions && (m.reactions.mine || m.reactions.theirs)}
          {@const r = m.reactions}
          <span class="reactions" aria-label="Reactions: {[r.theirs && `${name} ${r.theirs}`, r.mine && `you ${r.mine}`].filter(Boolean).join(', ')}">
            {#if r.theirs}<span title={name}>{r.theirs}</span>{/if}{#key r.mine}{#if r.mine}<button type="button" class="mine" in:pop aria-label="Take off your {r.mine}" title="Yours. Click to take it off." onclick={() => onreact(m, "")}>{r.mine}</button>{/if}{/key}
          </span>
        {/if}
        {#if !m.file && (row.meta || m.edited)}
          <span class="meta">
            {stamp(time, m.sent_at_ms)}{#if m.edited && !m.deleted}{stamp(time, m.sent_at_ms) && " · "}edited{/if}{#if m.outgoing && !m.deleted}<span class="state">{" · "}{@render delivery(stateLabel(m, name, contact.online, readUpTo))}</span>{/if}
          </span>
        {/if}
      </li>
      {/if}
    {:else}
      <li class="hint">
        <img class="hint-emote" class:hello src={singing} alt="" />
        <span>{hello ? `You and ${name} are connected. Say hello!` : `No messages yet. Say hello to ${name}.`}</span>
        {#if !contact.online}<span class="small">Messages wait on your computer until {name} is online.</span>{/if}
      </li>
    {/each}
  </ol>
  </div>
  </div>
  </div>
  {/key}
  {#if behind > 0}
    <button type="button" class="new-pill" onclick={() => {
      toEnd();
      log?.focus();
    }}>{behind} new {behind === 1 ? "message" : "messages"} <Icon name="down" size="1rem" /></button>
  {/if}
  </div>
  {#if waits && !transfers.some((t) => t.status === "offered")}<!-- a question comes first: a small window has no room for both -->
    <p class="wait-note"><img src={sleeping} alt="" /><span class="wait-hint">{waits}</span></p>
  {/if}
  <Transfers {transfers} {name} {onanswer} {onshow} {ondismiss} ondone={() => (draft.trim() ? log : field)?.focus()} />
  {#if viewing?.file}
    {@const v = viewing}
    <ImageViewer
      src={mediaURL(v)}
      name={v.file?.name ?? ""}
      caption={stamp(time, v.sent_at_ms)}
      onclose={() => (viewing = null)}
      onshow={() => onshowfile(v)}
    />
  {/if}
  {#if tooOld}
    <p class="compose-note muted small">{name}'s Beluga is older: messages arrive, but reactions, edits and deletes reach {name} only after an update.</p>
  {/if}
  {#if editId || quoteBar}
    <div class="compose-bar">
      <span class="compose-what">
        {#if editId}
          <strong>Editing</strong>
        {:else if quoteBar}
          <strong>Replying to {quoteBar.who === "you" ? "yourself" : name}</strong>
          <span class="quote-text" dir="auto">{quoteBar.text}</span>
        {/if}
      </span>
      <button type="button" class="link-btn" onclick={cancelCompose} title="Escape">Cancel</button>
    </div>
  {/if}
  <form class="composer" onsubmit={submit}>
    <button type="button" class="slot" onclick={onpick} {disabled} aria-label="Send a file to {name}" title="Send a file (or drop it here)"><Icon name="attach" /></button>
    <label class="sr" for="draft">Message to {name}</label>
    <textarea
      id="draft"
      rows="1"
      bind:this={field}
      value={draft}
      oninput={(e) => (drafts[contact.short] = e.currentTarget.value)}
      onkeydown={keydown}
      {disabled}
      placeholder={editId ? "Edit your message" : "Write a message"}
    ></textarea>
    <button type="submit" class="slot send" class:ready={!!draft.trim()} disabled={disabled || busy || !draft.trim()} aria-label="Send" title="Send (Enter)">
      {#key sent}<span class="plane" class:fly={sent > 0}><Icon name="send" /></span>{/key}
    </button>
  </form>
</section>
