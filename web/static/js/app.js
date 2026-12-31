// The worker makes the app installable and shows a page when offline.
if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/static/sw.js", { scope: "/" });
}

// The server shows times in the browser's zone, which it reads from this cookie.
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
if (zone) {
  const secure = location.protocol === "https:" ? "; Secure" : "";
  document.cookie = `tz=${zone}; path=/; SameSite=Lax; max-age=31536000${secure}`;
}

// A select marked data-autosubmit submits its form when changed. The CSP blocks
// inline handlers, so this lives here.
document.addEventListener("change", (event) => {
  const el = event.target;
  if (el instanceof HTMLSelectElement && el.hasAttribute("data-autosubmit")) {
    el.form?.submit();
  }
});

// A form marked data-confirm asks before it submits.
document.addEventListener("submit", (event) => {
  const question = event.target.getAttribute("data-confirm");
  if (question && !window.confirm(question)) {
    event.preventDefault();
  }
});
