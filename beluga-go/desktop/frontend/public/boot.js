// Sets the theme of the last run before the first paint (lib/themes.ts rememberTheme), so a dark theme doesn't open with
// a light flash. A plain file, loaded before the styles: the CSP allows no inline script. The settings, read from the
// node's app a moment later, decide.
(function () {
  try {
    var t = JSON.parse(localStorage.getItem("beluga.theme"));
    var root = document.documentElement;
    Object.keys(t.colors).forEach(function (k) {
      if (/^--[a-z-]+$/.test(k) && /^#[0-9a-f]{6}$/i.test(t.colors[k])) root.style.setProperty(k, t.colors[k]);
    });
    root.style.colorScheme = t.dark ? "dark" : "light";
  } catch (e) {
    // first run, or no storage: app.css has Beluga's colours
  }
})();
