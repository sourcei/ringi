// Applies this device's appearance before the app loads, so the page never
// flashes the wrong colours.
// - Theme: "light" or "dark" if chosen on this device; otherwise the device setting.
// - Palette: "slate" or "paper" if chosen on this device; otherwise the
//   organisation's default, cached from the last session; otherwise slate.
// Kept tiny and dependency-free; the app changes both through src/theme.ts,
// which must use the same keys and colours.
(function () {
  var COLORS = {
    slate: { light: "#eceef1", dark: "#0e1016" },
    paper: { light: "#f5f3ee", dark: "#121110" },
  };
  try {
    var root = document.documentElement;
    var palette = localStorage.getItem("ringi.palette") || localStorage.getItem("ringi.org-palette");
    if (palette !== "paper") palette = "slate";
    root.dataset.palette = palette;
    var theme = localStorage.getItem("ringi.theme");
    if (theme === "light" || theme === "dark") root.dataset.theme = theme;
    var metas = document.querySelectorAll('meta[name="theme-color"]');
    for (var i = 0; i < metas.length; i++) {
      var mode = theme === "light" || theme === "dark" ? theme : metas[i].media.indexOf("dark") >= 0 ? "dark" : "light";
      metas[i].setAttribute("content", COLORS[palette][mode]);
    }
  } catch (e) {
    // Storage blocked (private mode): Slate, following the device.
  }
})();
