<script lang="ts">
  // Make your own theme. Four main colours; the rest follows, and "All colours" is there for those who want it. The
  // draft shows only in the preview box, so a bad choice can't make the app itself unreadable, and it is saved only
  // when every colour pair can be read.
  import { tick } from "svelte";
  import Dialog from "./Dialog.svelte";
  import LookPreview from "./LookPreview.svelte";
  import { derive, edit, fixAll, fixFor, isDark, issueText, mainOf, mainRoles, newID, roleLabels, takenName, validName } from "./custom";
  import { check, cssVar, isHex, roleNames, themes, type Role, type Roles, type Theme } from "./themes";

  interface Props {
    /** The theme being changed, or the one a new theme starts from. */
    start: Theme;
    editing: boolean;
    taken: string[];
    onleave?: () => void;
    onclose: () => void;
    onsave: (t: Theme) => Promise<void>;
    ondelete?: () => Promise<void>;
  }
  let { start, editing, taken, onleave, onclose, onsave, ondelete }: Props = $props();
  // svelte-ignore state_referenced_locally
  const firstName = editing ? start.name : "My theme";
  // svelte-ignore state_referenced_locally
  let name = $state(firstName);
  // svelte-ignore state_referenced_locally
  let roles: Roles = $state({ ...start.roles });
  // svelte-ignore state_referenced_locally
  let from = $state(start.id);
  let typed: Partial<Record<Role, string>> = $state({}); // hex fields while they aren't a colour yet
  const pinned = new Set<Role>(); // set by hand since the editor opened: they stay when a main colour changes
  let busy = $state(false);
  let deleting = $state(false);
  let discarding = $state(false);
  let dialog: Dialog | undefined = $state();
  let root: HTMLElement | undefined = $state();
  let error = $state("");
  let box: HTMLElement | undefined = $state();

  const issues = $derived(check(roles));
  const others = roleNames.filter((r) => !(mainRoles as readonly string[]).includes(r));
  const canSave = $derived(!issues.length && validName(name) && !takenName(name) && !Object.keys(typed).length && !busy);

  $effect(() => {
    if (!box) return;
    for (const r of roleNames) box.style.setProperty(cssVar(r), roles[r]);
    box.style.colorScheme = isDark(roles.bg) ? "dark" : "light";
  });

  // The preview stays on top while the choices scroll under it: what is scrolled to, or focused, stops below it.
  $effect(() => {
    const scroller = box?.closest<HTMLElement>(".dialog-body");
    if (!box || !scroller || !window.ResizeObserver) return;
    const preview = box;
    const ro = new ResizeObserver(() => {
      const sticky = getComputedStyle(preview).position === "sticky";
      scroller.style.scrollPaddingTop = sticky ? `${preview.offsetHeight + 8}px` : "";
    });
    ro.observe(preview);
    return () => {
      ro.disconnect();
      scroller.style.scrollPaddingTop = "";
    };
  });

  function set(role: Role, color: string) {
    if (isHex(color)) {
      delete typed[role];
      if (others.includes(role)) pinned.add(role);
      roles = edit(roles, role, color, pinned);
    } else typed[role] = color;
  }

  function startFrom(id: string) {
    const t = themes.find((x) => x.id === id);
    if (!t) return;
    from = id;
    typed = {};
    pinned.clear();
    roles = { ...t.roles };
  }

  async function run(fn: () => Promise<void>) {
    busy = true;
    error = "";
    try {
      await fn();
    } catch (e) {
      error = e && typeof e === "object" && "message" in e ? String(e.message) : String(e);
    } finally {
      busy = false;
    }
  }

  const changed = $derived(name !== firstName || Object.keys(typed).length > 0 || roleNames.some((r) => roles[r] !== start.roles[r]));

  /** The keyboard goes on from where it was: the first of these that is there. */
  async function focusOn(...selectors: string[]) {
    await tick();
    for (const sel of selectors) {
      const el = root?.querySelector<HTMLElement>(sel);
      if (el) return el.focus();
    }
  }

  function mayclose(): boolean {
    if (!changed || discarding) return !changed;
    discarding = true;
    deleting = false;
    focusOn(".keep");
    return false;
  }

  const save = () =>
    run(() => onsave({ id: editing ? start.id : newID(taken), name: name.trim(), group: "mine", dark: isDark(roles.bg), roles: { ...roles } }).then(() => dialog?.finish()));
  const remove = () => run(() => ondelete!().then(() => dialog?.finish()));
</script>

{#snippet colour(role: Role)}
  <div class="colour">
    <input type="color" aria-label={roleLabels[role]} value={roles[role]} oninput={(e) => set(role, e.currentTarget.value)} />
    <span>{roleLabels[role]}</span>
    <input
      class="hex"
      type="text"
      spellcheck="false"
      maxlength="7"
      aria-label="{roleLabels[role]}, colour code"
      aria-invalid={typed[role] !== undefined}
      value={typed[role] ?? roles[role]}
      oninput={(e) => set(role, e.currentTarget.value.trim())}
    />
  </div>
{/snippet}

<Dialog title={editing ? "Change your theme" : "Make your own theme"} {mayclose} {onleave} {onclose} bind:this={dialog}>
  <div class="editor" bind:this={root}>
    <div class="editor-preview" bind:this={box}><LookPreview /></div>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <div class="name-row">
      <label for="theme-name">Name</label>
      <input id="theme-name" type="text" maxlength="40" bind:value={name} aria-describedby="theme-name-note" />
    </div>
    <p id="theme-name-note" class="error small" aria-live="polite">{takenName(name) ? "One of Beluga's themes has that name." : ""}</p>
    {#if !editing}
      <div class="name-row">
        <label for="theme-from">Start from</label>
        <select id="theme-from" value={from} onchange={(e) => startFrom(e.currentTarget.value)}>
          {#each themes as t (t.id)}<option value={t.id}>{t.name}</option>{/each}
        </select>
      </div>
    {/if}
    <div class="colours">
      {#each mainRoles as r (r)}{@render colour(r)}{/each}
    </div>
    <div aria-live="polite">
      {#if issues.length}
        <div class="issues">
          <p><strong>Some of this is hard to read.</strong> Beluga keeps every theme readable, so fix it before saving.</p>
          <ul>
            {#each issues.slice(0, 4) as i (i.fg + i.bg)}
              {@const fix = fixFor(roles, i)}
              <li>
                <span>{issueText(i)}</span>
                {#if fix}
                  <button type="button" onclick={() => {
                    set(fix.role, fix.color);
                    focusOn(".issues li button", ".issues .primary", ".save");
                  }}>
                    <span class="swatch" aria-hidden="true" style:background={fix.color}></span> Fix it
                  </button>
                {/if}
              </li>
            {/each}
          </ul>
          <button type="button" class="primary" onclick={() => {
              typed = {};
              roles = fixAll(roles);
              focusOn(".save:not(:disabled)", "#theme-name");
            }}>{issues.length > 1 ? `Fix all ${issues.length}` : "Fix it for me"}</button>
        </div>
      {:else}
        <p class="ok-text small">Everything is easy to read.</p>
      {/if}
    </div>
    <details class="theme-fold">
      <summary>All colours</summary>
      <div class="colours all">
        {#each others as r (r)}{@render colour(r)}{/each}
      </div>
      <p class="all-reset"><button type="button" class="link-btn" onclick={() => (pinned.clear(), (typed = {}), (roles = derive(mainOf(roles))))}>Work these out from the main colours again</button></p>
    </details>
    <div class="dialog-actions">
      {#if discarding}
        <span class="verified-note plain">Discard your changes?</span>
        <button type="button" class="keep" onclick={() => ((discarding = false), focusOn("#theme-name"))}>Keep editing</button>
        <button type="button" class="danger" onclick={() => dialog?.finish()}>Discard</button>
      {:else if deleting}
        <span class="verified-note plain">Delete this theme?</span>
        <button type="button" class="keep" onclick={() => ((deleting = false), focusOn(".delete"))}>Keep it</button>
        <button type="button" class="danger" disabled={busy} onclick={remove}>Delete</button>
      {:else}
        {#if ondelete}<button type="button" class="push-left delete" onclick={() => ((deleting = true), focusOn(".keep"))}>Delete…</button>{/if}
        <button type="button" class="primary save" disabled={!canSave} onclick={save}>Save theme</button>
      {/if}
    </div>
  </div>
</Dialog>
