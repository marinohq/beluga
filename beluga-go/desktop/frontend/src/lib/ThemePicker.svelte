<script lang="ts">
  // A grid of theme cards for one brightness. Each card is a radio button drawn as a tiny chat in the theme's own
  // colours; the name is the label, so the colours never carry meaning alone.
  import { themesFor, type Theme } from "./themes";

  interface Props {
    label: string;
    dark: boolean;
    current: string;
    mine?: Theme[];
    onpick: (id: string) => void;
  }
  let { label, dark, current, mine = [], onpick }: Props = $props();
  const groups = $derived([...themesFor(dark), { label: "Mine", themes: mine.filter((t) => t.dark === dark) }].filter((g) => g.themes.length));
</script>

<fieldset class="theme-picker" role="radiogroup" aria-label={label}>
  {#each groups as g (g.label)}
    <p class="theme-group">{g.label}</p>
    <div class="theme-grid">
      {#each g.themes as t (t.id)}
        <label class="theme-card">
          <input type="radio" class="sr" name={dark ? "dark_theme" : "light_theme"} value={t.id} checked={t.id === current} onchange={() => onpick(t.id)} />
          <span class="theme-mini" aria-hidden="true" style:background={t.roles.bg} style:border-color={t.roles.line}>
            <span class="mini-side" style:background={t.roles.panel} style:border-color={t.roles.line}><span style:background={t.roles.accent}></span></span>
            <span class="mini-log">
              <span class="mini-in" style:background={t.roles.inBubble}><span style:background={t.roles.text}></span></span>
              <span class="mini-out" style:background={t.roles.outBubble}><span style:background={t.roles.onOutBubble}></span></span>
            </span>
          </span>
          <span class="theme-name">{t.name}</span>
        </label>
      {/each}
    </div>
  {/each}
</fieldset>
