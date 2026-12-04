<script lang="ts">
  import Icon from "./Icon.svelte";
  import Portrait from "./Portrait.svelte";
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
  const sorted = $derived(sortContacts(contacts));
</script>

<nav class="sidebar" aria-label="Contacts">
  <header class="me">
    <span class="me-text">
      <span class="brand">Beluga</span>
      <span class="me-name" title={me.short}>{displayName(me)}</span>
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
          <Portrait short={c.short} online={c.online} portrait={c.portrait} picture={c.picture} />
          <span class="cname" dir="auto">{displayName(c)}{#if c.verified}<span class="tick" aria-hidden="true">✓</span>{/if}</span>
          <span class="sr">{c.verified ? ", verified" : ""}, {c.online ? "online" : "offline"}{n ? `, ${n} unread` : ""}</span>
          {#if n}<span class="badge" aria-hidden="true">{n}</span>{/if}
        </button>
      </li>
    {/each}
  </ul>
</nav>
