// The invite page's script, against the shared vectors: what a web link opens is exactly the invite it carries.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { appLink } from "../src/scripts/invite.js";

const { vectors } = JSON.parse(readFileSync(new URL("../../spec/vectors/invite.json", import.meta.url), "utf8"));

test("a web link opens the same invite in the app", () => {
  for (const v of vectors) {
    assert.equal(appLink(new URL(v.link).hash), v.uri);
    assert.equal(appLink(new URL(v.link).hash.toUpperCase()), v.uri);
  }
});

test("anything else opens nothing", () => {
  const code = vectors[0].uri.split("/").pop();
  for (const hash of ["", "#", "#abc", "#javascript:alert(1)", "#" + code + "<b>", "#" + code + "%20", "#" + "a".repeat(4001)]) {
    assert.equal(appLink(hash), "", hash.slice(0, 40));
  }
});

test("the web link's address is this page's", () => {
  // Both nodes write this address into invites: moving the page would break every link already sent.
  assert.ok(vectors.every((v) => v.link.startsWith("https://marinohq.github.io/beluga/invite/#")));
});
