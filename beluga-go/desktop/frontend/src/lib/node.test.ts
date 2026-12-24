// What leaves the page for the browser: the Go side takes the trackers out, and the result is checked again.
import { beforeEach, expect, it, vi } from "vitest";

const go = vi.hoisted(() => ({ clean: vi.fn(), open: vi.fn() }));
vi.mock("../../bindings/github.com/marinohq/beluga/beluga-go/desktop/beluga.js", () => ({ CleanLink: go.clean }));
vi.mock("../../bindings/events/index.js", () => ({ BelugaEvent: {} }));
vi.mock("@wailsio/runtime", () => ({ Browser: { OpenURL: go.open }, Clipboard: {}, Events: {} }));
import { openLink } from "./node";

beforeEach(() => vi.resetAllMocks());

it("opens the cleaned link", async () => {
  go.clean.mockResolvedValue("https://example.org/a?id=7");
  await openLink("https://example.org/a?utm_source=x&id=7");
  expect(go.clean).toHaveBeenCalledWith("https://example.org/a?utm_source=x&id=7");
  expect(go.open.mock.calls).toEqual([["https://example.org/a?id=7"]]);
});

it("opens nothing that isn't a web address", async () => {
  go.clean.mockImplementation(async (u: string) => u);
  await expect(openLink("file:///etc/passwd")).rejects.toThrow("can't be opened");
  expect(go.open).not.toHaveBeenCalled();
});
