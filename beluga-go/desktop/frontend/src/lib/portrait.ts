// One Balu per contact (assets/brand/portraits, rules in its README): a pose and a colour from the short ID. To tell
// contacts apart at a glance, never proof of who someone is.
import data from "../../../../../assets/brand/portraits/portraits.json";

const files = import.meta.glob<string>("../../../../../assets/brand/portraits/*.svg", { eager: true, query: "?url", import: "default" });
const urls = Object.fromEntries(Object.entries(files).map(([file, url]) => [file.replace(/^.*\/|\.svg$/g, ""), url]));

export interface Portrait {
  pose: string;
  tint: string;
  url: string;
}

export function portrait(short: string): Portrait {
  let h = 0x811c9dc5;
  for (const b of new TextEncoder().encode(short)) h = Math.imul(h ^ b, 0x01000193);
  h = Math.imul(h ^ (h >>> 15), 0x2c1b3c6d);
  h ^= h >>> 13;
  const pose = data.poses[(h & 0xffff) % data.poses.length];
  return { pose, tint: data.tints[(h >>> 16) % data.tints.length], url: urls[pose] };
}

/** The poses and colours a user may choose for their own picture (app-protocol §5.5 `portrait`). */
export const poses: readonly string[] = data.poses;
export const tints: readonly string[] = data.tints;

/** A drawn Balu by its protocol id, "<pose>-<tint index>", or null for one this app doesn't draw. */
export function chosen(id: string): Portrait | null {
  const m = /^([a-z]{1,16})-([0-9])$/.exec(id);
  if (!m || !urls[m[1]] || !poses.includes(m[1])) return null;
  const tint = tints[Number(m[2])];
  return tint ? { pose: m[1], tint, url: urls[m[1]] } : null;
}

/** What someone looks like: their own picture, else the Balu they chose, else the one drawn from their ID. */
export type Face = ({ kind: "balu" } & Portrait) | { kind: "picture"; url: string };

export function face(short: string, portraitId = "", picture = ""): Face {
  if (/^[0-9a-f]{64}$/.test(picture)) return { kind: "picture", url: `/media/picture/${picture}` };
  return { kind: "balu", ...(chosen(portraitId) ?? portrait(short)) };
}
