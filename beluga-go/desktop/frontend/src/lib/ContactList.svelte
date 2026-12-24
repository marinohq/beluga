<script lang="ts">
  import Icon from "./Icon.svelte";
  import Portrait from "./Portrait.svelte";
  import { displayName, sortContacts, type Contact, type Pending } from "./chat";

  interface Props {
    contacts: Contact[];
    pending?: Pending[];
    oncancel?: (short: string) => void;
    selected: string | null;
    unread: Record<string, number>;
    me: { name: string; short: string };
    onselect: (short: string) => void;
    oninvite: () => void;
    onadd: () => void;
    onsettings?: () => void;
  }
  let { contacts, pending = [], oncancel = () => {}, selected, unread, me, onselect, oninvite, onadd, onsettings = () => {} }: Props = $props();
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
          type="button"
          class="contact"
          data-short={c.short}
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
    {#each pending as p (p.short)}
      <li>
        <div class="contact waiting" title="Not reachable yet. Beluga keeps trying until {new Date(p.expires_ms).toLocaleString()}">
          <Portrait short={p.short} online={false} />
          <span class="cname" dir="auto">{p.name || p.short}<span class="muted">{" · waiting…"}</span></span>
          <span class="sr">, not reachable yet; Beluga keeps trying</span>
          <button type="button" class="icon-btn" aria-label="Stop trying to add {p.name || p.short}" title="Stop trying" onclick={() => oncancel(p.short)}><Icon name="close" /></button>
        </div>
      </li>
    {/each}
  </ul>
</nav>
