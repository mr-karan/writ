// The control UI's one script. Pages read and work without it: it adds
// local-time titles, load age, sidebar drawer and Ctrl K command palette,
// copy buttons, fold/open all changes, live apply logs, and Escape close.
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
const closeMenu = () => {
  if (menu?.open && !wide.matches) {
    menu.open = false;
    menu.querySelector("summary")?.focus();
  }
};
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || e.defaultPrevented) return;
  for (const p of picks) {
    if (p.open) {
      p.open = false;
      p.querySelector("summary").focus();
    }
  }
  closeMenu();
});

// A run that applies shows its log as it grows: each request long-polls
// for the lines past those shown, and the log stays at its end unless the
// reader scrolled up. A 429 counts the person's requests in every tab, so
// the script asks again a second later. When the run ends or a request
// fails otherwise, the page reloads; without the script it reloads itself.
const log = document.querySelector("pre[data-follow]");
if (log) {
  let next = Number(log.dataset.next) || 0;
  log.scrollTop = log.scrollHeight;
  const follow = async () => {
    try {
      const r = await fetch(log.dataset.follow + "?after=" + next);
      if (r.status === 429) {
        setTimeout(follow, 1000);
        return;
      }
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
  const base = Date.parse(loaded.dateTime);
  const rels = [...document.querySelectorAll("time[data-relative][datetime]")];
  const relative = (diff, kind) => {
    const abs = Math.abs(diff);
    if (abs < 60000) return kind === "ago" ? "just now" : "now";
    const n = abs < 3600000 ? Math.floor(abs / 60000) + " min"
      : abs < 172800000 ? Math.floor(abs / 3600000) + " h"
      : Math.floor(abs / 86400000) + " days";
    return diff > 0 ? "in " + n : n + " ago";
  };
  const tick = () => {
    const elapsed = performance.now();
    loaded.textContent = relative(-elapsed, "ago");
    if (Number.isNaN(base)) return;
    const now = base + elapsed;
    for (const el of rels) {
      const at = Date.parse(el.dateTime);
      if (!Number.isNaN(at)) el.textContent = relative(at - now, el.dataset.relative);
    }
  };
  tick();
  setInterval(tick, 30000);
}

// Keep the active tab in view on load without scrolling the page.
for (const tabs of document.querySelectorAll(".tabs")) {
  const cur = tabs.querySelector("a[aria-current]");
  if (cur) {
    tabs.scrollLeft = Math.max(0, cur.offsetLeft - (tabs.clientWidth - cur.offsetWidth) / 2);
  }
}

const menu = document.querySelector("details.menu");
const wide = matchMedia("(min-width: 64rem)");
const sync = () => { if (menu) menu.open = wide.matches; };
sync();
wide.addEventListener("change", sync);
menu?.querySelector(".menu-backdrop")?.addEventListener("click", closeMenu);

// A form marked data-once sends once: a second click while the first
// request runs would submit the action again.
for (const form of document.querySelectorAll("form[data-once]")) {
  form.addEventListener("submit", () => {
    for (const b of form.querySelectorAll("button[type=submit]")) {
      b.disabled = true;
    }
  });
}

// A link to a folded change or rule unfolds it.
const unfold = () => {
  const t = document.getElementById(decodeURIComponent(location.hash.slice(1)));
  if (t?.matches("details")) t.open = true;
};
unfold();
addEventListener("hashchange", unfold);

// Reload when the plan's status or newer plan changes.
const watched = document.querySelector("[data-watch]");
if (watched) {
  const poll = async () => {
    if (document.hidden) {
      return;
    }
    try {
      const r = await fetch(location.pathname + "/status");
      if (!r.ok) {
        return;
      }
      const p = await r.json();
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
  // A tab left open shows what was true when it was left: check at once
  // on the way back, before anyone acts on it.
  document.addEventListener("visibilitychange", poll);
  addEventListener("focus", poll);
  addEventListener("pageshow", (e) => { if (e.persisted) poll(); });
}

// A page of a plan still being made reloads once the plan ends. The
// request is held until then, or for 20 seconds. A server that restarted
// holds none, so ask again no sooner than every 3 seconds.
if (document.querySelector("[data-planning]")) {
  const follow = async () => {
    const asked = performance.now();
    try {
      const r = await fetch(location.pathname + "/status");
      if (!r.ok) throw new Error(r.status);
      if ((await r.json()).status !== "planning") {
        location.reload();
        return;
      }
      setTimeout(follow, Math.max(0, asked + 3000 - performance.now()));
    } catch {
      setTimeout(() => location.reload(), 5000);
    }
  };
  follow();
}

// Command palette (Ctrl K / Cmd K or /).
const palBtn = document.querySelector(".pal-open");
const wrap = document.querySelector(".pal-wrap");
if (palBtn && wrap) {
  const sa = (n, k, v) => n.setAttribute(k, v);
  if (/Mac|iPhone|iPad/i.test(navigator.platform)) palBtn.lastChild.textContent = "Cmd K";
  palBtn.hidden = false;

  const [dlg, inp, esc, list] = [".pal", ".pal-in", ".pal-esc", ".pal-list"].map((s) => wrap.querySelector(s));
  let data, inflight, prev, opts = [], active = -1;
  const mk = (tag, cls, text, role) => {
    const n = Object.assign(document.createElement(tag), { className: cls, textContent: text || "" });
    if (role) sa(n, "role", role);
    return n;
  };

  const setActive = (i, scroll) => {
    active = opts.length ? (i + opts.length) % opts.length : -1;
    opts.forEach((o, j) => sa(o, "aria-selected", j === active));
    if (active < 0) inp.removeAttribute("aria-activedescendant");
    else {
      sa(inp, "aria-activedescendant", opts[active].id);
      if (scroll) opts[active].scrollIntoView({ block: "nearest" });
    }
  };

  const render = () => {
    const raw = inp.value.trim();
    const terms = raw ? raw.toLowerCase().split(/\s+/) : [];
    const lim = terms.length ? 12 : 6;
    const d = data || { pages: [], stacks: [], plans: [], runs: [] };
    const groups = [];
    for (const [title, items, max] of [["Pages", d.pages, 20], ["Stacks", d.stacks, lim], ["Merge requests", d.merge_requests || [], lim], ["Plans", d.plans, lim], ["Runs", d.runs, lim]]) {
      const hit = items.filter((it) => terms.every((t) => `${it.label} ${it.id || ""} ${it.sub || ""} ${title}`.toLowerCase().includes(t))).slice(0, max);
      if (title == "Stacks" && d.stacks_more) hit.push({ label: "More on the Stacks page", href: "/ui/stacks?find=" + encodeURIComponent(raw) });
      if (hit.length) groups.push([title, hit]);
    }
    const direct = [];
    const add = (arr, id, kind, base) => { if (!arr.some((x) => x.id === id)) direct.push({ id, label: "Open " + kind, sub: kind, href: base + id }); };
    if (/^[0-9a-f]{32}$/i.test(raw)) add(d.plans, raw.toLowerCase(), "plan", "/ui/plans/");
    else if (/^[A-Z2-7]{26}$/i.test(raw)) {
      const id = raw.toUpperCase();
      add(d.runs, id, "run", "/ui/runs/");
      add(d.plans, id, "plan", "/ui/plans/");
    }
    if (direct.length) groups.unshift(["Jump to", direct]);

    opts = [];
    const frag = document.createDocumentFragment();
    for (const [title, items] of groups) {
      frag.append(mk("div", "pal-group", title, "presentation"));
      for (const it of items) {
        const idx = opts.length;
        const a = mk("a", "pal-item", "", "option");
        Object.assign(a, { id: "pal-opt-" + idx, href: it.href, tabIndex: -1, onmouseenter: () => setActive(idx), onclick: () => close(false) });
        if (it.id) a.append(mk("code", "id", it.id.slice(0, 8)));
        a.append(mk("span", "pal-lbl", it.label));
        if (it.sub) a.append(mk("span", "pal-sub", it.sub));
        opts.push(a);
        frag.append(a);
      }
    }
    if (!opts.length && data) frag.append(mk("p", "empty", "No matches.", "status"));
    list.replaceChildren(frag);
    setActive(0);
  };

  const open = () => {
    if (!wrap.hidden) return;
    if (menu?.open && !wide.matches) menu.open = false;
    prev = document.activeElement;
    wrap.hidden = false;
    inp.value = "";
    render();
    inp.focus();
    if (!inflight) {
      inflight = fetch("/ui/palette")
        .then((r) => (r.ok ? r.json() : null))
        .then((d) => { if (d?.pages) { data = d; if (!wrap.hidden) render(); } })
        .catch(() => {})
        .finally(() => { inflight = null; });
    }
  };

  const close = (restore = true) => {
    if (wrap.hidden) return;
    wrap.hidden = true;
    inp.removeAttribute("aria-activedescendant");
    if (restore && prev?.isConnected) prev.focus();
    prev = null;
  };

  palBtn.onclick = open;
  esc.onclick = () => close();
  wrap.onclick = (e) => { if (e.target === wrap) close(); };
  inp.oninput = render;
  dlg.onkeydown = (e) => {
    const k = e.key;
    if (k === "Escape") { e.stopPropagation(); close(); }
    else if (k === "ArrowDown" || k === "ArrowUp") setActive(active + (k === "ArrowDown" ? 1 : -1), true);
    else if (k === "Enter" && active >= 0) {
      const href = opts[active].href;
      close(false);
      e.metaKey || e.ctrlKey ? window.open(href, "_blank") : location.assign(href);
    } else if (k === "Tab") (document.activeElement === inp ? esc : inp).focus();
    else return;
    e.preventDefault();
  };
  document.addEventListener("keydown", (e) => {
    const mod = e.ctrlKey || e.metaKey;
    if (mod && !e.altKey && e.key.toLowerCase() === "k") { wrap.hidden ? open() : close(); }
    else if (e.key === "/" && !mod && !e.altKey && wrap.hidden && !e.target?.closest?.("input,textarea,select,[contenteditable]")) open();
    else return;
    e.preventDefault();
  });
}
