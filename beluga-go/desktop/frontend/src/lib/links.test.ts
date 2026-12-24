import { describe, expect, it } from "vitest";
import { linkify, openable } from "./links";

const links = (s: string) => linkify(s).filter((p) => p.url);

describe("linkify", () => {
  it("cuts a message into text and links, and loses nothing", () => {
    for (const s of ["", "no link", "see https://example.org/a?b=c#d now", "https://a.example,https://b.example", "a://b http://", "😀 HTTPS://Example.org 😀"])
      expect(linkify(s).map((p) => p.text).join("")).toBe(s);
    expect(linkify("see https://example.org/a?b=c now")).toEqual([
      { text: "see " },
      { text: "https://example.org/a?b=c", url: "https://example.org/a?b=c", host: "example.org", odd: false },
      { text: " now" },
    ]);
  });

  it("leaves the sentence's punctuation out", () => {
    const cases: [string, string][] = [
      ["Look: https://example.org.", "https://example.org"],
      ["(https://example.org/a)", "https://example.org/a"],
      ["https://en.example.org/Whale_(animal)", "https://en.example.org/Whale_(animal)"],
      ["(see https://en.example.org/Whale_(animal)).", "https://en.example.org/Whale_(animal)"],
      ["https://example.org/a?!…", "https://example.org/a"],
      ["<https://example.org/a>", "https://example.org/a"],
    ];
    for (const [s, want] of cases) expect(links(s).map((p) => p.text), s).toEqual([want]);
  });

  it("links only http and https", () => {
    for (const s of ["javascript://example.org/%0aalert(1)", "file:///etc/passwd", "data://x", "beluga://invite/abc", "ftp://example.org", "www.example.org", "xhttps://example.org", "https://", "http://[bad"])
      expect(links(s), s).toEqual([]);
  });

  it("is no link when a name in the address hides the site", () => {
    expect(links("https://bank.example@evil.example/login")).toEqual([]);
    expect(links("https://bank.example:x@evil.example")).toEqual([]);
  });

  it("shows the real site when the words don't", () => {
    const [cyrillic] = links("https://аpple.example/x"); // the first letter is Cyrillic
    expect(cyrillic.host).toMatch(/^xn--/);
    expect(cyrillic.odd).toBe(true);
    const [back] = links("https://good.example\\.evil.example/");
    expect(back.host).toBe("good.example");
    expect(links("https://2130706433/")[0]).toMatchObject({ host: "127.0.0.1", odd: true });
    expect(links("https://Example.org:443/a")[0]).toMatchObject({ host: "example.org", odd: false });
    expect(links("https://example.org:8443/a")[0]).toMatchObject({ host: "example.org:8443", odd: false });
  });

  it("stops at characters nobody sees", () => {
    expect(links("https://example.org/\u202Egnp.exe")[0].text).toBe("https://example.org/");
    expect(links("https://exam\u200Bple.org/")[0].text).toBe("https://exam");
  });

  it("stays quick and small on a hostile message", () => {
    expect(links("https://a.example ".repeat(3000))).toHaveLength(50);
    const t = performance.now();
    for (const s of ["https://a.example/" + ")".repeat(60_000), "https://".repeat(8000), "https://a.example/" + ".".repeat(60_000), "://".repeat(20_000)]) linkify(s);
    expect(performance.now() - t).toBeLessThan(5000); // a quadratic one takes minutes
  });
});

describe("openable", () => {
  it("gives the browser only plain web addresses", () => {
    expect(openable("https://bücher.example/ä b")).toBe("https://xn--bcher-kva.example/%C3%A4%20b");
    expect(openable("https://example.org/a;b?c=$1|2")).toBe("https://example.org/a%3Bb?c=%241%7C2");
    for (const s of ["javascript:alert(1)", "file:///etc/passwd", "https://u:p@example.org", "https://", "", "//example.org"]) expect(openable(s), s).toBe("");
  });
});
