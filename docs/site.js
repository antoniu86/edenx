// edenx.dev: the Copy button and the theme picker. The page works without this.

document.querySelectorAll("[data-copy]").forEach((button) => {
  const source = document.getElementById(button.dataset.copy);
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(source.textContent.trim());
      button.textContent = "Copied";
    } catch {
      // No clipboard access (old browser, http): select the text instead.
      const range = document.createRange();
      range.selectNodeContents(source);
      const sel = window.getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
      button.textContent = "Press Ctrl+C";
    }
    setTimeout(() => { button.textContent = "Copy"; }, 2000);
  });
});

const picker = document.querySelector(".theme-picker");
if (picker) {
  const img = document.getElementById("theme-img");
  const cmd = document.getElementById("theme-cmd");
  const name = document.getElementById("theme-name");
  const desc = document.getElementById("theme-desc");
  const file = document.getElementById("theme-file");
  const buttons = [...picker.querySelectorAll("button")];

  const show = (button) => {
    const t = button.dataset;
    buttons.forEach((b) => b.setAttribute("aria-pressed", String(b === button)));
    img.src = `img/themes/${t.theme}.webp`;
    img.alt = `eden in the ${t.theme} theme, editing ${t.file}`;
    cmd.textContent = `eden --theme ${t.theme} ${t.file}`;
    name.textContent = t.theme;
    desc.textContent = t.note;
    file.textContent = `Shown with ${t.file} (${t.lang}).`;
  };

  buttons.forEach((b, i) => {
    b.addEventListener("click", () => show(b));
    // Arrow keys move between themes, like F2 does in eden.
    b.addEventListener("keydown", (e) => {
      const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
      if (!step) return;
      e.preventDefault();
      const next = buttons[(i + step + buttons.length) % buttons.length];
      next.focus();
      show(next);
    });
  });

  // Fetch the other themes once the section is near, so switching is instant.
  new IntersectionObserver((entries, obs) => {
    if (entries.some((e) => e.isIntersecting)) {
      buttons.forEach((b) => { new Image().src = `img/themes/${b.dataset.theme}.webp`; });
      obs.disconnect();
    }
  }, { rootMargin: "400px" }).observe(picker);
}
