<script lang="ts">
  import { onMount } from "svelte";
  import AddDialog from "./lib/AddDialog.svelte";
  import ContactList from "./lib/ContactList.svelte";
  import Conversation from "./lib/Conversation.svelte";
  import Icon from "./lib/Icon.svelte";
  import InviteDialog from "./lib/InviteDialog.svelte";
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
    totalUnread,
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
  import * as node from "./lib/node";
  import { applyAppearance, defaults, needsWelcome, type Settings } from "./lib/settings";
  import BackupNudge from "./lib/BackupNudge.svelte";
  import { firstRunLine, readProtection, showBackupNudge, type Protection, type ProtectionActions } from "./lib/protection";
  import { applyTheme, rememberTheme, themeFor } from "./lib/themes";
  import { applyWallpaper } from "./lib/wallpaper";

  type DialogName = "invite" | "add" | "verify" | "remove" | "rename" | "settings" | null;

  let st: ChatState = $state(emptyState());
  let me = $state({ name: "", short: "" });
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

  // What the node reports about locking its files (null: nothing, and then nothing is shown). The actions stay empty
  // until the app has bindings for them.
  let protection: Protection | null = $state(null);
  const protectionActions: ProtectionActions = {};
  const nudge = $derived(showBackupNudge(protection, st.contacts.length, settings.backup_nudged, protectionActions));

  async function nudged() {
    try {
      settings = await node.saveSettings({ change: { backup_nudged: true } });
    } catch (e) {
      error = node.errorText(e);
    }
  }

  const current = $derived(st.contacts.find((c) => c.short === st.selected) ?? null);
  const unread = $derived(totalUnread(st));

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

  async function answer(id: string, accept: boolean) {
    try {
      await node.acceptFile(id, accept);
      st = answerOffer(st, id, accept);
      error = "";
    } catch (e) {
      error = node.errorText(e);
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

  onMount(() => {
    const off = node.onEvent((e) => {
      const before = st.contacts.length;
      st = applyEvent(st, e);
      if (ready && before === 0 && st.contacts.length === 1) hello = st.contacts[0].short;
    });
    const scheme = (e: MediaQueryListEvent) => (systemDark = e.matches);
    darkQuery.addEventListener("change", scheme);
    Promise.all([node.info(), node.contacts(), node.settings().catch((e) => {
        error = `Your settings couldn't be read, so Beluga shows its own for now. ${node.errorText(e)}`;
        return { ...defaults, onboarded: true };
      })])
      .then(([i, cs, s]) => {
        me = i;
        protection = readProtection(i);
        settings = s;
        // Events may have added contacts while the list loaded; keep both.
        const seen = new Set(cs.map((c) => c.short));
        st = { ...st, contacts: [...cs, ...st.contacts.filter((c) => !seen.has(c.short))] };
        welcome = needsWelcome(s, st.contacts.length);
      })
      .catch((e) => (error = node.errorText(e)))
      .finally(() => (ready = true));
    return () => {
      off();
      darkQuery.removeEventListener("change", scheme);
    };
  });

  async function open(short: string) {
    st = select(st, short);
    error = "";
    if (st.loaded[short]) return;
    try {
      const past = await node.history(short); // first: messages may arrive meanwhile
      st = mergeHistory(st, short, past);
    } catch (e) {
      error = node.errorText(e);
    }
  }

  async function send(text: string): Promise<boolean> {
    const short = st.selected;
    if (!short) return false;
    try {
      const m = await node.send(short, text);
      st = { ...st, history: { ...st.history, [short]: upsertMessage(st.history[short] ?? [], m) } };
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
    try {
      settings = await node.saveSettings({ change: { onboarded: true } });
    } catch (e) {
      error = node.errorText(e);
    }
    if (next !== "later") show(next);
  }
</script>

{#if !ready}
  <p class="sr" role="status">Loading…</p>
{:else if welcome}
  <Welcome locked={firstRunLine(protection)} name={me.name} onnamed={(i) => (me = i)} ondone={welcomed} />
{:else}
<div class="shell">
  <ContactList
    contacts={st.contacts}
    selected={st.selected}
    unread={st.unread}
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
    {#if nudge}
      <BackupNudge
        onsave={() => {
          nudged();
          settingsSection = "protection";
          show("settings");
        }}
        ondismiss={nudged}
      />
    {/if}
    {#if current}
      <Conversation
        contact={current}
        messages={st.history[current.short] ?? []}
        hello={hello === current.short}
        loaded={!!st.loaded[current.short]}
        onsend={send}
        onverify={() => show("verify")}
        onremove={() => show("remove")}
        onrename={() => show("rename")}
        transfers={transfersFor(st, current.short)}
        onpick={pick}
        onanswer={answer}
        onshow={showDownload}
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
  <AddDialog onclose={close} onadded={added} />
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
  <SettingsDialog short={me.short} section={settingsSection} {protection} {protectionActions} onprotection={(p) => (protection = p)} name={me.name} {settings} {systemDark} onclose={close} onnamed={(i) => (me = i)} onsettings={(s) => (settings = s)} />
{/if}
{/key}
