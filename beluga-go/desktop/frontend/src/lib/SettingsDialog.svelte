<script lang="ts">
  // Settings (G4): your name, the one network switch (Nearby, design rule 1), and how the app looks. Every change
  // applies at once; there is no Save button to forget.
  import { onMount, tick } from "svelte";
  import Dialog from "./Dialog.svelte";
  import ProtectionCard from "./ProtectionCard.svelte";
  import FacePicker from "./FacePicker.svelte";
  import LookPreview from "./LookPreview.svelte";
  import Tabs from "./Tabs.svelte";
  import ThemePicker from "./ThemePicker.svelte";
  import WallpaperPicker from "./WallpaperPicker.svelte";
  import * as node from "./node";
  import type { Protection } from "./protection";
  import type { ProtectionFlow } from "./protection-flow.svelte";
  import type { Change, Nearby, Settings } from "./settings";
  import { partnerHint, themeFor, type Theme } from "./themes";
  import { customThemes, stored } from "./custom";
  import ThemeEditor from "./ThemeEditor.svelte";
  import { wallpapers } from "./wallpaper";

  interface Props {
    name: string;
    short?: string;
    portrait?: string;
    picture?: string;
    /** Which section opens first. */
    section?: string;
    settings: Settings;
    systemDark?: boolean;
    protection?: Protection | null;
    flow?: ProtectionFlow;
    onclose: () => void;
    onnamed: (info: node.Info) => void;
    onsettings: (s: Settings) => void;
  }
  let { name, short = "", portrait = "", picture = "", section = "look", settings, systemDark = false, protection = null, flow, onclose, onnamed, onsettings }: Props = $props();
  // svelte-ignore state_referenced_locally
  let draft = $state(name);
  let nameNote = $state("");
  let near: Nearby | null = $state(null);
  let nearBusy = $state(false);
  let receipts: boolean | null = $state(null);
  let receiptsBusy = $state(false);
  let error = $state("");
  // svelte-ignore state_referenced_locally
  let tab = $state(section);
  const tabs = $derived([
    { id: "look", label: "Appearance" },
    { id: "you", label: "You" },
    ...(protection && flow ? [{ id: "protection", label: "Protection" }] : []),
    { id: "nearby", label: "Nearby" },
    { id: "about", label: "About" },
  ]);

  onMount(() => {
    node.nearby().then((n) => (near = n)).catch((e) => (error = node.errorText(e)));
    node.receipts().then((r) => (receipts = r.on)).catch((e) => (error = node.errorText(e)));
  });

  async function toggleReceipts() {
    if (receipts === null || receiptsBusy) return;
    receiptsBusy = true;
    error = "";
    try {
      receipts = (await node.setReceipts(!receipts)).on;
    } catch (err) {
      error = node.errorText(err);
    } finally {
      receiptsBusy = false;
    }
  }

  async function saveName(e: Event) {
    e.preventDefault();
    nameNote = "";
    try {
      onnamed(await node.setName(draft));
      nameNote = "Saved. Your contacts will see it the next time they're connected.";
    } catch (err) {
      nameNote = node.errorText(err);
    }
  }

  async function toggleNearby() {
    if (!near || nearBusy) return;
    nearBusy = true;
    error = "";
    try {
      near = await node.setNearby(!near.on);
    } catch (err) {
      error = node.errorText(err);
    } finally {
      nearBusy = false;
    }
  }

  async function change<K extends keyof Change>(key: K, value: Change[K]) {
    try {
      onsettings(await node.saveSettings({ change: { [key]: value } }));
    } catch (err) {
      error = node.errorText(err);
      back();
    }
  }
  /** After a save that failed, the controls show what is stored again; focus, scrolling and open folds stay. */
  let choices: HTMLElement | undefined = $state();
  function back() {
    const now: Record<string, unknown> = { ...settings, light_theme: light.id, dark_theme: dark.id };
    for (const i of choices?.querySelectorAll("input") ?? []) i.checked = i.type === "radio" ? now[i.name] === i.value : !!now[i.name];
  }

  const hint = $derived(partnerHint(settings));
  // The accent choice belongs to the two default themes; the others bring their own.
  const theme = $derived(themeFor(settings, systemDark));
  const hasAccents = $derived(["beluga-light", "beluga-dark"].includes(theme.id));
  const own = $derived(customThemes(settings.custom));
  const light = $derived(themeFor({ ...settings, theme: "light" }, false));
  const dark = $derived(themeFor({ ...settings, theme: "dark" }, true));

  // The editor: a new theme from the one in use, or one of the user's own.
  let editor: { start: Theme; editing: boolean } | null = $state(null);

  /** Saves a theme and puts it on: in its slot, and in view when the mode was fixed to the other brightness. */
  async function saveTheme(t: Theme) {
    const change: Change = t.dark ? { dark_theme: t.id } : { light_theme: t.id };
    if (settings.theme !== "system") change.theme = t.dark ? "dark" : "light";
    onsettings(await node.saveSettings({ saveTheme: stored(t), change }));
  }
  // The button that opened the editor may be gone (a deleted theme): the keyboard stays with the others.
  let make: HTMLButtonElement | undefined = $state();
  async function editorLeft() {
    await tick();
    if (document.activeElement === document.body) make?.focus();
  }
  async function deleteTheme(id: string) {
    onsettings(await node.saveSettings({ deleteTheme: id }));
  }

  const modes = [
    ["system", "Same as my desktop"],
    ["light", "Light"],
    ["dark", "Dark"],
  ] as const;
  const accents = [
    ["blue", "Signal blue"],
    ["deep", "Deep sea"],
  ] as const;
  const shapes = [
    ["round", "Round"],
    ["soft", "Very round"],
    ["square", "Square"],
  ] as const;
  const sizes = [
    ["normal", "Normal"],
    ["large", "Large"],
    ["larger", "Larger"],
  ] as const;
</script>

<Dialog title="Settings" {onclose} wide>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  <Tabs label="Settings" {tabs} current={tab} onselect={(id) => (tab = id)}>
  {#if tab === "look"}
  <section class="setting look">
      {#key theme.id}<LookPreview />{/key}
      <div class="look-choices" bind:this={choices}>
    <fieldset class="seg">
      <legend>Light or dark</legend>
      {#each modes as [v, label] (v)}
        <label class="choice"><input type="radio" name="theme" value={v} checked={settings.theme === v} onchange={() => change("theme", v)} /> {label}</label>
      {/each}
    </fieldset>
    {#if settings.theme !== "dark"}
      <details class="theme-fold" open={settings.theme === "light" || !systemDark}>
        <summary>Light theme: <strong>{light.name}</strong></summary>
        <ThemePicker label="Light theme" dark={false} current={light.id} mine={own} onpick={(id) => change("light_theme", id)} />
      </details>
    {/if}
    {#if settings.theme !== "light"}
      <details class="theme-fold" open={settings.theme === "dark" || systemDark}>
        <summary>Dark theme: <strong>{dark.name}</strong></summary>
        <ThemePicker label="Dark theme" dark current={dark.id} mine={own} onpick={(id) => change("dark_theme", id)} />
      </details>
    {/if}
    {#if hint}
      <p class="muted small">
        {hint.key === "dark_theme" ? "For the night:" : "For the day:"}
        <button type="button" class="link-btn" onclick={() => change(hint.key, hint.theme.id)}>use {hint.theme.name} too</button>
      </p>
    {/if}
    <div class="own-themes">
      <button type="button" bind:this={make} onclick={() => (editor = { start: { ...theme }, editing: false })}>Make your own theme</button>
      {#each own as t (t.id)}
        <button type="button" onclick={() => (editor = { start: t, editing: true })}>Change {t.name}</button>
      {/each}
    </div>
    {#if hasAccents}
      <fieldset class="seg">
        <legend>Accent colour</legend>
        {#each accents as [v, label] (v)}
          <label class="choice"><input type="radio" name="accent" value={v} checked={settings.accent === v} onchange={() => change("accent", v)} />
            <span class="swatch swatch-{v}" aria-hidden="true"></span> {label}</label>
        {/each}
      </fieldset>
    {/if}
    <details class="theme-fold">
      <summary>Chat wallpaper: <strong>{wallpapers.find((w) => w.id === settings.wallpaper)?.label ?? "None"}</strong></summary>
      <WallpaperPicker current={settings.wallpaper} {theme} onpick={(id) => change("wallpaper", id)} />
    </details>
    <fieldset class="seg">
      <legend>Message bubbles</legend>
      {#each shapes as [v, label] (v)}
        <label class="choice"><input type="radio" name="bubbles" value={v} checked={settings.bubbles === v} onchange={() => change("bubbles", v)} /> {label}</label>
      {/each}
    </fieldset>
    <fieldset class="seg">
      <legend>Text size</legend>
      {#each sizes as [v, label] (v)}
        <label class="choice"><input type="radio" name="text_size" value={v} checked={settings.text_size === v} onchange={() => change("text_size", v)} /> {label}</label>
      {/each}
    </fieldset>
    <label class="choice"><input type="checkbox" name="compact" checked={settings.compact} onchange={(e) => change("compact", e.currentTarget.checked)} /> Compact layout</label>
    <label class="choice"><input type="checkbox" name="reduce_motion" checked={settings.reduce_motion} onchange={(e) => change("reduce_motion", e.currentTarget.checked)} /> Reduce motion</label>
    </div>
  </section>
  {:else if tab === "you"}
  <section class="setting">
    <form class="name-row" onsubmit={saveName}>
      <label for="set-name">Your name</label>
      <input id="set-name" type="text" maxlength="64" autocomplete="nickname" bind:value={draft} />
      <button type="submit" disabled={draft.trim() === name}>Save</button>
    </form>
    <p class="muted small" aria-live="polite">{nameNote || "Your contacts see it. A contact who renamed you keeps their name for you."}</p>
  </section>
  <FacePicker {short} {portrait} {picture} onchange={onnamed} />
  <section class="setting">
    <div class="switch-row">
      <span id="receipts-label">Read receipts</span>
      <button
        type="button"
        role="switch"
        class="switch"
        aria-checked={receipts ?? false}
        aria-labelledby="receipts-label"
        aria-describedby="receipts-note"
        disabled={receipts === null || receiptsBusy}
        onclick={toggleReceipts}
      ><span class="knob" aria-hidden="true"></span></button>
    </div>
    <p id="receipts-note" class="muted small">
      Off: nobody learns when you read their messages, and you don't see when they read yours. Receipts work only between two people who both turn them on.
    </p>
  </section>
  <section class="setting">
    <div class="switch-row">
      <span id="updates-label">Tell me when a new Beluga is out</span>
      <button
        type="button"
        role="switch"
        class="switch"
        aria-checked={!settings.updates_off}
        aria-labelledby="updates-label"
        aria-describedby="updates-note"
        onclick={() => change("updates_off", !settings.updates_off)}
      ><span class="knob" aria-hidden="true"></span></button>
    </div>
    <p id="updates-note" class="muted small">
      Once a day Beluga asks GitHub for its newest version, through Tor when it can, and sends nothing about you. Nothing is installed without you.
    </p>
  </section>
  {:else if tab === "protection" && protection && flow}
  <ProtectionCard {protection} {flow} />
  {:else if tab === "nearby"}
  <section class="setting">
    <div class="switch-row">
      <span id="nearby-label">Chat with contacts in Bluetooth range, with no network</span>
      <button
        type="button"
        role="switch"
        class="switch"
        aria-checked={near?.on ?? false}
        aria-labelledby="nearby-label"
        aria-describedby="nearby-note"
        disabled={!near || !near.available || nearBusy}
        onclick={toggleNearby}
      ><span class="knob" aria-hidden="true"></span></button>
    </div>
    <p id="nearby-note" class="muted small">
      {#if near && !near.available}
        This computer has no Bluetooth that Beluga can use.
      {:else}
        Your computer stays invisible to strangers. Contacts you invite while this is on can reach you by Bluetooth. It also shows them your Bluetooth address.
      {/if}
    </p>
  </section>
  {:else}
  <section class="setting">
    <p>Beluga sends messages and files straight to your contacts' devices. There is no account and no company server in the middle.</p>
    <p class="small">Your ID: <code>{short}</code> <span class="muted">· Friends don't need this.</span></p>
    <p class="muted small">Community themes are the work of their authors (Catppuccin, Nord, Gruvbox, Dracula, Tokyo Night, Rosé Pine, Solarized, Everforest, Kanagawa, One Dark), used under the MIT licence, some with slightly darker or lighter shades so that text stays readable.</p>
  </section>
  {/if}
  </Tabs>
</Dialog>

{#key editor}
{#if editor}
  {@const e = editor}
  <ThemeEditor
    start={e.start}
    editing={e.editing}
    taken={own.map((t) => t.id)}
    onleave={editorLeft}
    onclose={() => (editor = null)}
    onsave={saveTheme}
    ondelete={e.editing ? () => deleteTheme(e.start.id) : undefined}
  />
{/if}
{/key}
