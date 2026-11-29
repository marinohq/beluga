<script lang="ts">
  import signal from "../../../../../assets/emotes/belu-signal.svg";
  import sleeping from "../../../../../assets/emotes/belu-sleeping.svg";
  import singing from "../../../../../assets/emotes/belu-singing.svg";
  import Icon from "./Icon.svelte";
  import { displayName, sortContacts, type Contact } from "./chat";

  interface Props {
    contacts: Contact[];
    selected: string | null;
    unread: Record<string, number>;
    me: { name: string; short: string };
    onselect: (short: string) => void;
    oninvite: () => void;
    onadd: () => void;
    onsettings?: () => void;
  }
  let { contacts, selected, unread, me, onselect, oninvite, onadd, onsettings = () => {} }: Props = $props();
  // Presence emotes (plan §3): signal = online, sleeping = offline, singing = new message.
  const emote = (c: Contact, n: number) => (n ? singing : c.online ? signal : sleeping);
  const sorted = $derived(sortContacts(contacts));
</script>

<nav class="sidebar" aria-label="Contacts">
  <header class="me">
    <span class="me-text">
      <span class="brand">Beluga</span>
      <span class="me-name" title={me.short}>{me.name || me.short}</span>
    </span>
    <button type="button" class="icon-btn settings-btn" aria-label="Settings" title="Settings" onclick={onsettings}><Icon name="settings" /></button>
  </header>
  <div class="side-actions">
    <button type="button" onclick={oninvite}>Invite</button>
    <button type="button" onclick={onadd}>Add contact</button>
  </div>
  <ul class="contacts">
    {#each sorted as c (c.short)}
      {@const n = unread[c.short] ?? 0}
      <li>
        <button
          class="contact"
          class:active={c.short === selected}
          aria-current={c.short === selected ? "true" : undefined}
          onclick={() => onselect(c.short)}
        >
          <img class="presence" class:away={!c.online && !n} src={emote(c, n)} alt="" />
          <span class="cname" dir="auto">{displayName(c)}{#if c.verified}<span class="tick" aria-hidden="true"> ✓</span>{/if}</span>
          <span class="sr">{c.verified ? ", verified" : ""}, {c.online ? "online" : "offline"}{n ? `, ${n} unread` : ""}</span>
          {#if n}<span class="badge" aria-hidden="true">{n}</span>{/if}
        </button>
      </li>
    {/each}
  </ul>
</nav>
