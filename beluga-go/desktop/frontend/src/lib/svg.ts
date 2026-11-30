// Our own line drawings (assets/brand/ui-icons, assets/brand/wallpapers) hold nothing but <path d="…"/>; the colour
// comes from the theme.

export function paths(svg: string): string[] {
  return [...svg.matchAll(/<path d="([^"]+)"\/>/g)].map((m) => m[1]);
}
