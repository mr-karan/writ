// The control UI's one script. Pages read and work without it: it adds
// each time in the reader's own zone as the time's title, keeps the
// footer saying how long ago the page loaded, opens the sidebar's menu on
// a wide screen, adds a copy button beside each command a reader runs
// next and on a plan's raw diff, adds a button that opens or folds all
// the changes of a plan, follows the log of a run that applies, and
// closes an open picker on Escape or a click outside it.
const local = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
for (const el of document.querySelectorAll("time[datetime]")) {
  const at = new Date(el.dateTime);
  if (!Number.isNaN(at.getTime())) {
    el.title = local.format(at) + " in your time zone";
  }
}

// icon is an icon of the page's sprite.
const svg = "http://www.w3.org/2000/svg";
const icon = (name) => {
  const el = document.createElementNS(svg, "svg");
  el.setAttribute("class", "i");
  el.setAttribute("aria-hidden", "true");
  el.setAttribute("focusable", "false");
  const use = document.createElementNS(svg, "use");
  use.setAttribute("href", "#i-" + name);
  el.append(use);
  return el;
};

// copyButton is a button that copies what text returns.
const copyButton = (label, text) => {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "ghost small icon-only";
  button.setAttribute("aria-label", label);
  button.append(icon("copy"));
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(text());
      button.replaceChildren(icon("check"));
      button.setAttribute("aria-label", "Copied");
    } catch {
      button.setAttribute("aria-label", "Copy failed");
    }
    setTimeout(() => {
      button.replaceChildren(icon("copy"));
      button.setAttribute("aria-label", label);
    }, 2000);
  });
  return button;
};

// The clipboard exists only on a secure origin or loopback.
if (navigator.clipboard) {
  for (const code of document.querySelectorAll("code.cmd")) {
    code.after(" ", copyButton("Copy the command " + code.textContent, () => code.textContent));
  }
  for (const pre of document.querySelectorAll("pre[data-copy]")) {
    const button = copyButton("Copy " + pre.dataset.copy, () => pre.textContent);
    button.classList.add("copy");
    pre.before(button);
  }
}

// A plan's changes get one button that opens or folds all of them, at the
// end of the bar of their card.
const card = document.getElementById("h-changes")?.closest("section");
const end = card?.querySelector(".bar .end");
const changes = card ? [...card.querySelectorAll("details.change")] : [];
if (end && changes.length > 1) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "ghost";
  const name = () => {
    button.textContent = changes.every((d) => d.open) ? "Fold all" : "Open all";
  };
  button.addEventListener("click", () => {
    const open = !changes.every((d) => d.open);
    for (const d of changes) {
      d.open = open;
    }
  });
  for (const d of changes) {
    d.addEventListener("toggle", name);
  }
  name();
  end.append(button);
}

// A picker is a details element: it closes on Escape, giving the focus
// back to its handle, and on a click anywhere outside it.
const picks = [...document.querySelectorAll("details.pick")];
document.addEventListener("click", (e) => {
  for (const p of picks) {
    if (p.open && !p.contains(e.target)) {
      p.open = false;
    }
  }
});
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") {
    return;
  }
  for (const p of picks) {
    if (p.open) {
      p.open = false;
      p.querySelector("summary").focus();
    }
  }
});

// A run that applies shows its log as it grows. The script asks for the
// lines past those it has, which writ serve holds until one arrives or
// the run ends, appends them, and keeps the log at its end unless the
// reader scrolled up. When the run ends, or an answer fails, it reloads
// the page, which shows what the run left. Without the script the page
// reloads itself.
const log = document.querySelector("pre[data-follow]");
if (log) {
  let next = Number(log.dataset.next) || 0;
  log.scrollTop = log.scrollHeight;
  const follow = async () => {
    try {
      const r = await fetch(log.dataset.follow + "?after=" + next, { credentials: "same-origin" });
      const doc = await r.json();
      if (!r.ok || doc.status !== "applying") {
        location.reload();
        return;
      }
      if (doc.lines.length) {
        const atEnd = log.scrollTop + log.clientHeight >= log.scrollHeight - 4;
        log.append(doc.lines.join("\n") + "\n");
        next = doc.next;
        if (atEnd) {
          log.scrollTop = log.scrollHeight;
        }
      }
      follow();
    } catch {
      setTimeout(() => location.reload(), 5000);
    }
  };
  follow();
}

const loaded = document.querySelector("time[data-loaded]");
if (loaded) {
  // Counted from this page's load in this browser, so a clock that
  // differs from the server's does not shift it.
  const tick = () => {
    const min = Math.floor(performance.now() / 60000);
    loaded.textContent = min < 1 ? "just now" : min + " min ago";
  };
  tick();
  setInterval(tick, 30000);
}

// CSS shows the menu on a wide screen; opening it also tells a screen
// reader that it is expanded.
const menu = document.querySelector("details.menu");
const wide = matchMedia("(min-width: 64rem)");
const sync = () => {
  if (menu && wide.matches) {
    menu.open = true;
  }
};
sync();
wide.addEventListener("change", sync);

// A form marked data-once sends once: a second click while the first
// request runs would submit the action again.
for (const form of document.querySelectorAll("form[data-once]")) {
  form.addEventListener("submit", () => {
    for (const b of form.querySelectorAll("button[type=submit]")) {
      b.disabled = true;
    }
  });
}

// Reload when the plan's status or newer plan changes.
const watched = document.querySelector("[data-watch]");
if (watched) {
  const poll = async () => {
    if (document.hidden) {
      return;
    }
    try {
      const r = await fetch(location.pathname + "?as=json", { credentials: "same-origin" });
      if (!r.ok) {
        return;
      }
      const p = (await r.json()).plan;
      if (!p) {
        return;
      }
      const now = p.status + " | " + (p.newer_plan ?? "");
      const reason = document.querySelector("#override-reason");
      if (now !== watched.dataset.watch && !(reason && reason.value.trim())) {
        location.reload();
      }
    } catch {
      // A failed poll leaves the page as it is.
    }
  };
  setInterval(poll, 15000);
}
