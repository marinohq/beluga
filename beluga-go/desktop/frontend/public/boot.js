// Sets the theme of the last run before the first paint (lib/themes.ts rememberTheme), so a dark theme doesn't open with
// a light flash. A plain file, loaded before the styles: the CSP allows no inline script. The settings, read from the
// node's app a moment later, decide.
(function () {
  try {
    var t = JSON.parse(localStorage.getItem("beluga.theme"));
    var root = document.documentElement;
    // The theme roles by name, nothing else (lib/themes.ts cssVar).
    "bg panel line text muted accent on-accent in-bubble out-bubble on-out-bubble me ok warn warn-bg danger focus hover".split(" ").forEach(function (r) {
      var c = t.colors["--" + r];
      if (typeof c === "string" && /^#[0-9a-f]{6}$/i.test(c)) root.style.setProperty("--" + r, c);
    });
    root.style.colorScheme = t.dark ? "dark" : "light";
  } catch (e) {
    // first run, or no storage: app.css has Beluga's colours
  }
})();
