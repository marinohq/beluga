<script lang="ts">
  import { onMount, tick, untrack } from "svelte";
  import AddDialog from "./lib/AddDialog.svelte";
  import ContactList from "./lib/ContactList.svelte";
  import Conversation from "./lib/Conversation.svelte";
  import { leaveAll } from "./lib/Dialog.svelte";
  import Icon from "./lib/Icon.svelte";
  import InviteDialog from "./lib/InviteDialog.svelte";
  import Locked from "./lib/Locked.svelte";
  import RemoveDialog from "./lib/RemoveDialog.svelte";
  import RenameDialog from "./lib/RenameDialog.svelte";
  import SettingsDialog from "./lib/SettingsDialog.svelte";
  import VerifyDialog from "./lib/VerifyDialog.svelte";
  import Welcome from "./lib/Welcome.svelte";
  import sleeping from "../../../../assets/emotes/belu-sleeping.svg";
  import singing from "../../../../assets/emotes/belu-singing.svg";
  import signal from "../../../../assets/emotes/belu-signal.svg";
  import {
    answerOffer,
    applyEvent,
    dismissTransfer,
    totalUnread,
    unreadPreview,
    transfersFor,
    progressOf,
    emptyState,
    mergeHistory,
    removeContact,
    select,
    upsertContact,
    upsertMessage,
    type ChatState,
    type Contact,
    type Message,
  } from "./lib/chat";
  import { Composing } from "./lib/composing.svelte";
  import { keepFocus } from "./lib/focus";
  import * as node from "./lib/node";
  import { applyAppearance, defaults, needsWelcome, type Change, type Settings } from "./lib/settings";
  import BackupNudge from "./lib/BackupNudge.svelte";
  import UpdateNotice from "./lib/UpdateNotice.svelte";
  import { showUpdate, updateEvery, type Update } from "./lib/update";
  import ProtectDialog from "./lib/ProtectDialog.svelte";
  import ProtectionNotice from "./lib/ProtectionNotice.svelte";
  import RecoveryCode from "./lib/RecoveryCode.svelte";
  import { firstRunLine, readProtection, showBackupNudge, showCodeReminder, type Protection } from "./lib/protection";
  import { ProtectionFlow } from "./lib/protection-flow.svelte";
  import { applyTheme, rememberTheme, themeFor } from "./lib/themes";
  import { applyWallpaper } from "./lib/wallpaper";

  type DialogName = "invite" | "add" | "verify" | "remove" | "rename" | "settings" | "protect" | null;

  let st: ChatState = $state.raw(emptyState()); // never changed in place: a long conversation costs no signals
  let me: { name: string; short: string; portrait?: string; picture?: string } = $state({ name: "", short: "" });
  let error = $state("");
  let dialog: DialogName = $state(null);
  let opening = $state(0); // each opening is a dialog of its own, even right after the last one closed
  let settingsSection = $state("look");
  let settings: Settings = $state(defaults);
  let ready = $state(false); // contacts and settings loaded, so the welcome screens don't flash
  let welcome = $state(false);
  let hello: string | null = $state(null); // the first contact ever, while its conversation is still empty

  // The desktop's own light/dark preference, for Settings > "Same as my desktop".
  const darkQuery = window.matchMedia("(prefers-color-scheme: dark)");
  let systemDark = $state(darkQuery.matches);

  $effect(() => applyAppearance(settings));
  $effect(() => {
    if (!ready) return;
    const t = themeFor(settings, systemDark);
    applyTheme(t);
    rememberTheme(t);
    applyWallpaper(settings.wallpaper, t);
  });

  // What the node reports about locking its files (null: nothing, and then nothing is shown).
  let protection: Protection | null = $state(null);
  const { protectionActions } = node;
  const flow = new ProtectionFlow(protectionActions, {
    current: () => protection,
    changed: (p) => (protection = p),
    pending: () => settings.recovery_pending,
    remember: async (recovery_pending) => (settings = await node.saveSettings({ change: { recovery_pending } })),
    opened: load,
  });
  let codeLost = $state(false); // at start: the last recovery code was never confirmed
  const reminder = $derived(showCodeReminder(protection, codeLost && settings.recovery_pending, protectionActions));
  // A file that waits for an answer comes first: in a small window there is no room for both.
  const asked = $derived(!!st.selected && transfersFor(st, st.selected).some((t) => t.status === "offered"));
  const nudge = $derived(!reminder && showBackupNudge(protection, st.contacts.length, settings.backup_nudged, protectionActions) && !asked);
  const notice = $derived((flow.step === "working" && flow.watchers === 0) || flow.unseen);
  let update: Update | null = $state(null);
  const updating = $derived(ready && showUpdate(update, settings));

  // Asks the node whether a newer Beluga is out: at start and once a day, unless Settings turned it off. A failed
  // check (no network) says nothing; the next one tries again.
  async function checkUpdate() {
    if (settings.updates_off) return;
    try {
      update = await node.checkUpdate();
    } catch {
      // offline: try again tomorrow
    }
  }

  async function change(c: Change) {
    try {
      settings = await node.saveSettings({ change: c });
    } catch (e) {
      error = node.errorText(e);
    }
  }
  function openProtection() {
    settingsSection = "protection";
    show("settings");
  }

  const current = $derived(st.contacts.find((c) => c.short === st.selected) ?? null);
  const unread = $derived(totalUnread(st));
  const news = $derived(Object.fromEntries(Object.keys(st.unread).map((short) => [short, unreadPreview(st, short)])));
  const composing = new Composing(); // outlives the conversation on screen

  // The tray tooltip follows the unread count.
  $effect(() => {
    node.setUnread(unread).catch(() => {});
  });

  async function pick() {
    if (!st.selected) return;
    try {
      await node.pickAndSend(st.selected);
      error = "";
    } catch (e) {
      error = node.errorText(e);
    }
  }

  async function answer(id: string, accept: boolean): Promise<boolean> {
    try {
      await node.acceptFile(id, accept);
      st = answerOffer(st, id, accept);
      error = "";
      return true;
    } catch (e) {
      error = node.errorText(e);
      return false;
    }
  }

  async function showDownload(id: string) {
    try {
      await node.showDownload(id);
      error = "";
    } catch (e) {
      error = node.errorText(e);
    }
  }

  async function retryFile(m: Message) {
    try {
      await node.retryFile(m.contact, m.id);
      error = "";
    } catch (e) {
      error = node.errorText(e);
    }
  }

  async function showFile(m: Message) {
    try {
      await node.showFile(m.contact, m.id);
      error = "";
    } catch (e) {
      error = node.errorText(e);
    }
  }

  /** Everything the window starts with; again after locked messages were opened. */
  async function load() {
    try {
      const [i, s] = await Promise.all([
        node.info(),
        node.settings().catch((e) => {
          error = `Your settings couldn't be read, so Beluga shows its own for now. ${node.errorText(e)}`;
          return { ...defaults, onboarded: true };
        }),
      ]);
      settings = s;
      codeLost = s.recovery_pending;
      const p = readProtection(i);
      // A node that can't open its data has no contacts to ask for.
      const [cs, waiting] = p?.state === "key_missing" ? [[], []] : await Promise.all([node.contacts(), node.pending().catch(() => [])]);
      me = i;
      protection = p;
      // Events may have added contacts while the list loaded; keep both, and seed persisted unread counts.
      const seen = new Set(cs.map((c) => c.short));
      const unread = { ...st.unread };
      for (const c of cs) {
        if (c.short !== st.selected && typeof c.unread === "number" && c.unread > 0) {
          unread[c.short] = Math.max(unread[c.short] ?? 0, c.unread);
        }
      }
      st = { ...st, contacts: [...cs, ...st.contacts.filter((c) => !seen.has(c.short))], unread, pending: st.pending.length ? st.pending : waiting };
      welcome = needsWelcome(s, st.contacts.length);
    } catch (e) {
      error = node.errorText(e);
    }
  }

  onMount(keepFocus);
  onMount(() => {
    const off = node.onEvent((e) => {
      if (e.type === "notification.open") return visit(e.short ?? "");
      const before = st.contacts.length;
      const looked = looking();
      st = applyEvent(st, e, looked);
      if (e.type === "contact.add_failed") error = `${e.name || "Your friend"} couldn't be added: ${e.error || "the invite ended"}. Ask them for a new invite.`;
      if (looked && e.type === "chat.message" && e.message && e.message.contact === st.selected) seen(st.selected);
      if (ready && before === 0 && st.contacts.length === 1) hello = st.contacts[0].short;
    });
    const scheme = (e: MediaQueryListEvent) => (systemDark = e.matches);
    darkQuery.addEventListener("change", scheme);
    // Back in front: what arrived in the open conversation meanwhile is seen now.
    const front = () => {
      if (st.selected && st.unread[st.selected] && st.loaded[st.selected] && looking()) seen(st.selected);
    };
    window.addEventListener("focus", front);
    document.addEventListener("visibilitychange", front);
    load().finally(() => {
      ready = true;
      void checkUpdate();
    });
    const daily = setInterval(() => void checkUpdate(), updateEvery);
    return () => {
      clearInterval(daily);
      off();
      darkQuery.removeEventListener("change", scheme);
      window.removeEventListener("focus", front);
      document.removeEventListener("visibilitychange", front);
    };
  });

  /** Someone looks at the window: it isn't hidden, in the tray or behind another one. The node's counts follow only that. */
  const looking = () => document.visibilityState === "visible" && document.hasFocus();
  function seen(short: string) {
    st = select(st, short);
    node.markRead(short).catch(() => {});
  }

  async function open(short: string) {
    const unread = st.unread[short] ?? 0;
    st = select(st, short);
    error = "";
    tick().then(() => document.getElementById("draft")?.focus()); // ready to write, wherever it was opened from
    if (st.loaded[short]) {
      seen(short);
      return;
    }
    try {
      const past = await node.history(short); // first: messages may arrive meanwhile
      st = mergeHistory(st, short, past, !!node.historyBefore && past?.length >= node.historyLimit);
      if (st.selected === short && looking()) seen(short);
    } catch (e) {
      // Nothing was shown, so nothing was read.
      if (unread) st = { ...st, unread: { ...st.unread, [short]: Math.max(unread, st.unread[short] ?? 0) } };
      error = node.errorText(e);
    }
  }

  // A clicked notification: its conversation opens once the contacts are loaded and no dialog with unsaved words is open.
  let wanted = $state("");
  const known = (short: string) => st.contacts.some((c) => c.short === short);
  function visit(short: string) {
    if (ready && !known(short)) return;
    wanted = short;
    if (dialog && leaveAll()) dialog = null;
  }
  $effect(() => {
    if (!wanted || !ready || dialog || flow.code) return;
    const short = wanted;
    wanted = "";
    untrack(() => known(short) && void open(short));
  });

  /** Narrow windows show the contacts or one conversation: back to the contacts, and to the one that was open. */
  let cameBack = $state(false);
  async function back() {
    const short = st.selected;
    st = { ...st, selected: null };
    cameBack = true;
    await tick();
    document.querySelector<HTMLElement>(`.contact[data-short="${CSS.escape(short ?? "")}"]`)?.focus();
  }

  async function older(short: string) {
    const first = st.history[short]?.[0];
    if (!node.historyBefore || !first || st.older[short] === "loading" || st.older[short] === "end") return;
    st = { ...st, older: { ...st.older, [short]: "loading" } };
    try {
      const page = await node.historyBefore(short, first.id);
      if (st.older[short] !== "loading") return; // the contact was removed meanwhile
      const had = st.history[short]?.length ?? 0;
      st = mergeHistory(st, short, page?.messages, !!page?.more);
      // A page with nothing new was the last one, whatever it says.
      if ((st.history[short]?.length ?? 0) === had) st = { ...st, older: { ...st.older, [short]: "end" } };
    } catch (e) {
      if (st.older[short] !== "loading") return;
      st = { ...st, older: { ...st.older, [short]: "failed" } };
      error = node.errorText(e);
    }
  }

  async function send(text: string, replyTo = ""): Promise<boolean> {
    const short = st.selected;
    if (!short) return false;
    try {
      const m = await node.send(short, text, replyTo);
      st = { ...st, history: { ...st.history, [short]: upsertMessage(st.history[short] ?? [], m) } };
      error = "";
      return true;
    } catch (e) {
      error = node.errorText(e);
      return false;
    }
  }

  /** A reaction, edit or delete of [m]: the node answers with the changed message. */
  async function changeMessage(m: Message, run: () => Promise<Message | void>): Promise<boolean> {
    try {
      const got = await run();
      const list = st.history[m.contact] ?? [];
      if (got) st = { ...st, history: { ...st.history, [m.contact]: upsertMessage(list, got) } };
      else st = { ...st, history: { ...st.history, [m.contact]: list.filter((x) => x.id !== m.id) } };
      error = "";
      return true;
    } catch (e) {
      error = node.errorText(e);
      return false;
    }
  }

  function added(c: Contact) {
    if (st.contacts.length === 0) hello = c.short;
    st = upsertContact(st, c);
    dialog = null;
    open(c.short);
  }

  /** The friend's Beluga didn't answer: the node keeps trying, and the list shows it waiting. */
  function waiting() {
    dialog = null;
  }

  async function cancelWaiting(short: string) {
    try {
      await node.cancelPending(short);
      st = { ...st, pending: st.pending.filter((p) => p.short !== short) };
    } catch (e) {
      error = node.errorText(e);
    }
  }

  function removed(short: string) {
    st = removeContact(st, short);
    dialog = null;
  }

  function show(name: DialogName) {
    opening++;
    dialog = name;
  }
  const close = () => (dialog = null);

  async function welcomed(next: "invite" | "add" | "later") {
    welcome = false;
    await change({ onboarded: true });
    if (next !== "later") show(next);
  }
</script>

<!-- A reload must not take the one-time code away, or lose track of a lock in progress. -->
<svelte:window onbeforeunload={(e) => (flow.step === "code" || flow.step === "working") && e.preventDefault()} />

{#if !ready}
  <p class="sr" role="status">Loading…</p>
{:else if protection?.state === "key_missing"}
  <Locked {protection} {flow} />
{:else if welcome}
  <Welcome
    protection={flow.step === "working" ? "Locking your messages… Leave Beluga open." : firstRunLine(protection)}
    onprotect={protection?.state === "none" && protectionActions.protect && flow.step !== "working"
      ? () => {
          if (flow.step === "idle") flow.ask();
          show("protect");
        }
      : undefined}
    name={me.name}
    onnamed={(i) => (me = i)}
    ondone={welcomed}
  />
{:else}
<div class="shell" class:open={!!current} class:came-back={cameBack} class:alone={!st.contacts.length && !st.pending.length}>
  <ContactList
    contacts={st.contacts}
    pending={st.pending}
    oncancel={cancelWaiting}
    selected={st.selected}
    unread={st.unread}
    {news}
    {me}
    onselect={open}
    oninvite={() => show("invite")}
    onadd={() => show("add")}
    onsettings={() => {
      settingsSection = "look";
      show("settings");
    }}
  />
  <main class="main">
    {#if st.stopped}
      <p class="banner" role="alert">The Beluga node stopped ({st.stopped}). Restart the app to reconnect.</p>
    {/if}
    {#if error}
      <div class="banner" role="alert">
        <span>{error}</span>
        <button type="button" class="icon-btn" aria-label="Dismiss" title="Dismiss" onclick={() => (error = "")}><Icon name="close" size="1.1rem" /></button>
      </div>
    {/if}
    {#if notice}
      <ProtectionNotice {flow} onopen={openProtection} />
    {:else if reminder}
      <BackupNudge
        reminder
        busy={flow.busy}
        onsave={() => flow.recovery()}
        onhave={() => change({ recovery_pending: false })}
        ondismiss={() => (codeLost = false)}
      />
    {:else if nudge}
      <BackupNudge busy={flow.busy} onsave={() => flow.recovery()} ondismiss={() => change({ backup_nudged: true })} />
    {:else if updating && update}
      <UpdateNotice
        {update}
        onget={() => update && node.openRelease(update.url).catch((e) => (error = String(e)))}
        ondismiss={() => update && change({ update_dismissed: update.latest })}
      />
    {/if}
    {#if current}
      <Conversation
        contact={current}
        messages={st.history[current.short] ?? []}
        hello={hello === current.short}
        {composing}
        onback={back}
        elsewhere={unread}
        stopped={!!st.stopped}
        onlink={(url) => node.openLink(url).catch((e) => (error = node.errorText(e)))}
        loaded={!!st.loaded[current.short]}
        older={st.older[current.short] ?? "end"}
        onolder={() => older(current.short)}
        onsend={send}
        onreact={(m, emoji) => changeMessage(m, () => node.react(m.contact, m.id, emoji))}
        onedit={(m, text) => changeMessage(m, () => node.edit(m.contact, m.id, text))}
        ondelete={(m, both) => changeMessage(m, () => (both ? node.deleteForBoth(m.contact, m.id) : node.deleteHere(m.contact, m.id)))}
        readUpTo={st.readBy[current.short] ?? 0}
        tooOld={!!st.tooOld[current.short]}
        onverify={() => show("verify")}
        onremove={() => show("remove")}
        onrename={() => show("rename")}
        transfers={transfersFor(st, current.short)}
        onpick={pick}
        onanswer={answer}
        onshow={showDownload}
        ondismiss={(id) => (st = dismissTransfer(st, id))}
        progress={(m) => progressOf(st, m)}
        onretry={retryFile}
        onshowfile={showFile}
        disabled={!!st.stopped}
      />
    {:else}
      <section class="empty" aria-label="No conversation open">
        {#if st.contacts.length === 0}
          <img class="empty-emote" src={sleeping} alt="" />
          <h1>No contacts yet</h1>
          <p>Beluga has no accounts to search. You add people with an invite link: send yours, or use one a friend sent you.</p>
          <div class="empty-actions">
            <button type="button" class="primary" onclick={() => show("invite")}>Invite a friend</button>
            <button type="button" onclick={() => show("add")}>Add a friend's link</button>
          </div>
        {:else}
          <img class="empty-emote" class:hello={!!hello} src={hello ? singing : signal} alt="" />
          <h1>{hello ? "You're connected" : "Pick a contact"}</h1>
          <p>Messages go straight to your contact. If they are offline, Beluga sends them when they come online.</p>
        {/if}
      </section>
    {/if}
  </main>
</div>
{/if}

{#key opening}
{#if dialog === "invite"}
  <InviteDialog onclose={close} />
{:else if dialog === "add"}
  <AddDialog onclose={close} onadded={added} onwaiting={waiting} />
{:else if dialog === "verify" && current}
  <VerifyDialog contact={current} onclose={close} onchanged={(c) => (st = upsertContact(st, c))} />
{:else if dialog === "remove" && current}
  <RemoveDialog contact={current} onclose={close} onremoved={removed} />
{:else if dialog === "rename" && current}
  <RenameDialog
    contact={current}
    onclose={close}
    onrenamed={(c) => {
      st = upsertContact(st, c);
      dialog = null;
    }}
  />
{:else if dialog === "settings"}
  <SettingsDialog short={me.short} portrait={me.portrait} picture={me.picture} section={settingsSection} {protection} {flow} name={me.name} {settings} {systemDark} onclose={close} onnamed={(i) => (me = i)} onsettings={(s) => (settings = s)} />
{:else if dialog === "protect" && protection}
  <ProtectDialog {protection} {flow} onclose={close} />
{/if}
{/key}
{#if flow.code}
  <RecoveryCode code={flow.code} onwritten={() => flow.written()} />
{/if}
