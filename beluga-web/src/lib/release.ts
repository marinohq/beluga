// The newest release's files, read when the site is built: a visitor's browser asks nobody but this site. Without a release,
// without a network or with an answer that isn't what we expect, there is none, and the page offers the build instead.
import { readFile } from "node:fs/promises";

export interface File {
  url: string;
  size: string;
}
export interface Release {
  version: string;
  page: string;
  sums?: string;
  linux: { appimage?: File; deb?: File; rpm?: File; arch?: File };
  mac?: File;
  windows?: File;
  android: { arm64?: File; arm?: File };
}

interface Asset {
  name: string;
  browser_download_url: string;
  size: number;
}

const size = (n: number) => `${Math.max(1, Math.round(n / 1e6))} MB`;

/** The releases as GitHub lists them, newest first. `BELUGA_RELEASES` names a file with the same JSON (tests). */
async function list(repo: string): Promise<unknown> {
  if (process.env.BELUGA_RELEASES) return JSON.parse(await readFile(process.env.BELUGA_RELEASES, "utf8"));
  const token = process.env.GITHUB_TOKEN;
  const r = await fetch(`https://api.github.com/repos/${repo}/releases?per_page=5`, {
    headers: { accept: "application/vnd.github+json", ...(token ? { authorization: `Bearer ${token}` } : {}) },
    signal: AbortSignal.timeout(8000),
  });
  if (!r.ok) throw new Error(`GitHub answered ${r.status}`);
  return r.json();
}

export async function newest(repoUrl: string): Promise<Release | null> {
  try {
    const all = (await list(repoUrl.replace(/^https:\/\/github\.com\//, ""))) as { draft: boolean; tag_name: string; assets: Asset[] }[];
    for (const r of all) {
      if (r.draft) continue;
      // Only this repository's own release files may become a download button.
      const from = `${repoUrl}/releases/download/${encodeURIComponent(r.tag_name)}/`;
      const file = (end: RegExp): File | undefined => {
        const a = r.assets.find((x) => end.test(x.name) && x.browser_download_url.startsWith(from));
        return a && { url: a.browser_download_url, size: size(a.size) };
      };
      const out: Release = {
        version: r.tag_name.replace(/^v/, ""),
        page: `${repoUrl}/releases/tag/${encodeURIComponent(r.tag_name)}`,
        sums: file(/^SHA256SUMS$/)?.url,
        linux: {
          appimage: file(/^beluga-desktop-.*-linux-amd64\.AppImage$/),
          deb: file(/^beluga-desktop-.*-linux-amd64\.deb$/),
          rpm: file(/^beluga-desktop-.*-linux-amd64\.rpm$/),
          arch: file(/^beluga-desktop-.*-linux-amd64\.pkg\.tar\.zst$/),
        },
        mac: file(/^beluga-desktop-.*-macos-arm64\.tar\.gz$/),
        // The installer (it adds the firewall rule); releases before 0.1.0-alpha.3 had a zip.
        windows: file(/^beluga-desktop-.*-windows-amd64-setup\.exe$/) ?? file(/^beluga-desktop-.*-windows-amd64\.zip$/),
        android: {
          // From 0.1.0-alpha.3 one APK per processor; before, one APK for both.
          arm64: file(/^beluga-android-.*-arm64\.apk$/) ?? file(/^beluga-android-[^-]+(-(alpha|beta|rc)\.\d+)?\.apk$/),
          arm: file(/^beluga-android-.*-arm\.apk$/),
        },
      };
      if (out.mac || out.windows || out.android.arm64 || Object.values(out.linux).some(Boolean)) return out;
    }
  } catch (e) {
    console.warn(`[download] no release on the page: ${e instanceof Error ? e.message : e}`);
  }
  return null;
}
