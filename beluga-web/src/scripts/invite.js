// The invite page (src/pages/invite/index.astro) puts this file into the page as it is, allowed by its hash.
// The invite is in the address after "#": the browser keeps that part to itself, and nothing here sends it anywhere.

/** The app's own link for the invite in a location hash, or "" when there is none. */
export function appLink(hash) {
  const code = hash.replace(/^#/, "");
  return /^[a-z2-7]{60,4000}$/i.test(code) ? "beluga://invite/" + code.toLowerCase() : "";
}

if (typeof document !== "undefined") {
  const $ = (id) => document.getElementById(id);
  const show = () => {
    const link = appLink(location.hash);
    $("with").hidden = !link;
    $("without").hidden = !!link;
    if (link) {
      $("open").href = link;
      $("link").value = link;
      $("said").textContent = "";
    }
  };
  $("copy").addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText($("link").value);
      $("said").textContent = "Copied.";
    } catch {
      $("link").select();
      $("said").textContent = "Couldn't copy. The link is selected: copy it yourself.";
    }
  });
  addEventListener("hashchange", show);
  show();
}
