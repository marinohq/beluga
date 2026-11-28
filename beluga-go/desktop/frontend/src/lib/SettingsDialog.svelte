<script lang="ts">
  // Settings (G4): your name, the one network switch (Nearby, design rule 1), and how the app looks. Every change
  // applies at once; there is no Save button to forget.
  import { onMount } from "svelte";
  import Dialog from "./Dialog.svelte";
  import * as node from "./node";
  import type { Nearby, Settings } from "./settings";

  interface Props {
    name: string;
    settings: Settings;
    onclose: () => void;
    onnamed: (info: node.Info) => void;
    onsettings: (s: Settings) => void;
  }
  let { name, settings, onclose, onnamed, onsettings }: Props = $props();
  // svelte-ignore state_referenced_locally
  let draft = $state(name);
  let nameNote = $state("");
  let near: Nearby | null = $state(null);
  let nearBusy = $state(false);
  let error = $state("");

  onMount(() => {
    node.nearby().then((n) => (near = n)).catch((e) => (error = node.errorText(e)));
  });

  async function saveName(e: Event) {
    e.preventDefault();
    nameNote = "";
    try {
      onnamed(await node.setName(draft));
      nameNote = "Saved. New contacts will see this name.";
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

  async function change<K extends keyof Settings>(key: K, value: Settings[K]) {
    try {
      onsettings(await node.saveSettings({ ...settings, [key]: value }));
    } catch (err) {
      error = node.errorText(err);
    }
  }

  const themes = [
    ["system", "Same as my desktop"],
    ["light", "Light"],
    ["dark", "Dark"],
  ] as const;
  const accents = [
    ["blue", "Signal blue"],
    ["deep", "Deep sea"],
  ] as const;
  const sizes = [
    ["normal", "Normal"],
    ["large", "Large"],
    ["larger", "Larger"],
  ] as const;
</script>

<Dialog title="Settings" {onclose}>
  {#if error}<p class="error" role="alert">{error}</p>{/if}

  <section class="setting" aria-labelledby="set-you">
    <h3 id="set-you">You</h3>
    <form class="name-row" onsubmit={saveName}>
      <label for="set-name">Your name</label>
      <input id="set-name" type="text" maxlength="64" autocomplete="nickname" bind:value={draft} />
      <button type="submit" disabled={draft.trim() === name}>Save</button>
    </form>
    <p class="muted small" aria-live="polite">{nameNote || "Friends see it when they add you. Contacts you already have keep the name they gave you."}</p>
  </section>

  <section class="setting" aria-labelledby="set-nearby">
    <h3 id="set-nearby">Nearby</h3>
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

  <section class="setting" aria-labelledby="set-look">
    <h3 id="set-look">Appearance</h3>
    <fieldset>
      <legend>Theme</legend>
      {#each themes as [v, label] (v)}
        <label class="choice"><input type="radio" name="theme" value={v} checked={settings.theme === v} onchange={() => change("theme", v)} /> {label}</label>
      {/each}
    </fieldset>
    <fieldset>
      <legend>Accent colour</legend>
      {#each accents as [v, label] (v)}
        <label class="choice"><input type="radio" name="accent" value={v} checked={settings.accent === v} onchange={() => change("accent", v)} />
          <span class="swatch swatch-{v}" aria-hidden="true"></span> {label}</label>
      {/each}
    </fieldset>
    <fieldset>
      <legend>Text size</legend>
      {#each sizes as [v, label] (v)}
        <label class="choice"><input type="radio" name="text" value={v} checked={settings.text_size === v} onchange={() => change("text_size", v)} /> {label}</label>
      {/each}
    </fieldset>
    <label class="choice"><input type="checkbox" checked={settings.compact} onchange={(e) => change("compact", e.currentTarget.checked)} /> Compact contact list</label>
  </section>
</Dialog>
