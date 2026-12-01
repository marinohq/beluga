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
