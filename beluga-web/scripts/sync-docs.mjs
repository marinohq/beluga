// Copies repository docs and brand assets into the site before dev/build, so the spec, privacy
// page and threat model have a single source in the repo. Outputs are git-ignored.
// Relative links are rewritten: synced pages link to each other on the site; anything else
// links to the file in the repository browser (BELUGA_REPO_URL).
import { copyFile, mkdir, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { dirname, join, posix, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const web = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const repo = resolve(web, "..");
const repoUrl = (process.env.BELUGA_REPO_URL ?? "https://github.com/marinohq/beluga").replace(/\/$/, "");
const base = (process.env.BELUGA_BASE ?? "/").replace(/\/?$/, "/");

/** repo-relative source → site slug under /docs/reference/ */
const pages = {
  "PRIVACY.md": { slug: "privacy", order: 1, label: "Privacy" },
  "docs/threat-model.md": { slug: "threat-model", order: 2, label: "Threat model" },
  "spec/app-protocol.md": { slug: "app-protocol", order: 3, label: "Application protocol" },
  "spec/local-api.md": { slug: "local-api", order: 4, label: "Local API" },
  "spec/py-transport.md": { slug: "py-transport", order: 5, label: "Python transport" },
};

const outDocs = join(web, "src/content/docs/docs/reference");

function rewriteLinks(md, src) {
  const srcDir = posix.dirname(src);
  return md.replace(/\]\((?!https?:|mailto:|#)([^)\s]+)\)/g, (_m, target) => {
    const [path, anchor] = target.split("#");
    const repoPath = posix.normalize(posix.join(srcDir, path)).replace(/\/$/, "");
    const hash = anchor ? `#${anchor}` : "";
    const page = pages[repoPath];
    if (page) return `](${base}docs/reference/${page.slug}/${hash})`;
    const kind = repoPath.includes(".") ? "blob" : "tree";
    return `](${repoUrl}/${kind}/main/${repoPath}${hash})`;
  });
}

async function syncPages() {
  await rm(outDocs, { recursive: true, force: true });
  await mkdir(outDocs, { recursive: true });
  for (const [src, { slug, order, label }] of Object.entries(pages)) {
    const raw = await readFile(join(repo, src), "utf8");
    const lines = raw.split("\n");
    const h1 = lines.findIndex((l) => l.startsWith("# "));
    const title = h1 >= 0 ? lines[h1].slice(2).trim() : slug;
    const body = rewriteLinks(lines.filter((_, i) => i !== h1).join("\n"), src);
    const front = [
      "---",
      `title: ${JSON.stringify(title)}`,
      `editUrl: ${JSON.stringify(`${repoUrl}/edit/main/${src}`)}`,
      `sidebar: { order: ${order}, label: ${JSON.stringify(label)} }`,
      "---",
      `<!-- Generated from ${src} by scripts/sync-docs.mjs. Edit the source, not this file. -->`,
      "",
    ].join("\n");
    await writeFile(join(outDocs, `${slug}.md`), front + body);
  }
}

async function syncAssets() {
  const brand = join(web, "public/brand");
  await rm(brand, { recursive: true, force: true });
  await mkdir(join(brand, "emotes"), { recursive: true });
  // Everything in src/assets/ is generated and ignored, so a fresh checkout has no such folder.
  await mkdir(join(web, "src/assets"), { recursive: true });
  for (const f of await readdir(join(repo, "assets/emotes"))) {
    await copyFile(join(repo, "assets/emotes", f), join(brand, "emotes", f));
  }
  await copyFile(join(repo, "assets/fonts/BeluHand-Regular.woff"), join(web, "src/assets/BeluHand-Regular.woff"));
  await copyFile(join(repo, "assets/brand/wordmark.svg"), join(brand, "wordmark.svg"));
  for (const f of ["logo.svg", "logo-dark.svg"]) await copyFile(join(repo, "assets/brand", f), join(web, "src/assets", f));
  await copyFile(join(repo, "assets/brand/portraits/swim.svg"), join(web, "src/assets/belu-calf.svg"));
  // Emotes also go to src/assets/ so astro:assets can optimize them (hero images, error pages).
  for (const f of await readdir(join(repo, "assets/emotes"))) {
    await copyFile(join(repo, "assets/emotes", f), join(web, "src/assets", f));
  }
  await copyFile(join(repo, "assets/brand/tokens.css"), join(web, "src/styles/tokens.css"));
  await copyFile(join(repo, "assets/brand/system.css"), join(web, "src/styles/system.css"));
}

await Promise.all([syncPages(), syncAssets()]);
console.log(`synced ${Object.keys(pages).length} pages and brand assets from ${relative(web, repo) || "."}`);
