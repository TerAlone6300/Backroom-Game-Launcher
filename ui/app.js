(() => {
  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];
  const api = async (path, method = "GET", body) => {
    const response = await fetch(`/api/${path}`, {
      method,
      headers: { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data.error || `Request failed (${response.status})`);
    return data;
  };

  const state = {
    process: "stopped", // stopped | running | starting
    mode: "game", // game | server
    saved: {},
    javaAvailable: true,
    jarAvailable: true,
    busy: false,
  };

  // Only overwrite a field when the saved value changes, so polling keeps user edits.
  function fill(selector, value) {
    const text = String(value ?? "");
    if (state.saved[selector] === text) return;
    state.saved[selector] = text;
    $(selector).value = text;
  }

  async function save(body) {
    try {
      await api("settings", "PUT", body);
      state.saved = {};
      await refreshStatus();
      log("INFO", "Settings saved");
      return true;
    } catch (error) { log("ERROR", error.message); return false; }
  }

  async function refreshStatus() {
    try {
      const s = await api("status");
      fill("#set-max-mem", s.memoryMB);
      fill("#set-jvm", (s.jvmArgs || []).join("\n"));
      fill("#set-port", s.serverPort);
      fill("#set-host", s.host);
      fill("#set-java", s.javaPath);
      $("#java-name").textContent = s.javaAvailable ? s.javaVersion : "Java not found";
      $("#java-bin").textContent = s.javaAvailable ? s.java : "";
      $("#btn-install-runtime").hidden = s.javaAvailable;
      const tag = s.jarAvailable ? s.jarTag || "Local JAR" : "Not installed";
      $("#game-tag").textContent = tag;
      $("#dl-tag").textContent = tag;
      $("#game-path").textContent = s.jarAvailable ? s.jar : "Download the game first";
      state.javaAvailable = s.javaAvailable;
      state.jarAvailable = s.jarAvailable;
      if (s.version) $(".side-version").textContent = s.version;
      if (s.running) setProcess("running");
      else if (state.process === "running") setProcess("stopped");
      renderHome();
    } catch (error) { log("ERROR", error.message); }
  }

  function renderHome() {
    const running = state.process === "running";
    const missing = !state.jarAvailable || !state.javaAvailable;
    $("#cta-label").textContent = running ? "RUNNING" : missing ? "INSTALL & PLAY" : "PLAY GAME";
    $("#cta-sub").textContent = state.busy ? "Working…"
      : running ? "Click to open the console"
      : !state.javaAvailable ? "Java and game files needed"
      : !state.jarAvailable ? "Game download needed"
      : "Ready to launch";
    $("#btn-launch-game").disabled = state.busy;
    $("#pill-dot").classList.toggle("online", running);
    $("#pill-text").textContent = running ? "Process running" : "Not running";
  }

  async function playFromHome() {
    if (state.process === "running") return showView("console");
    if (state.busy) return;
    state.busy = true;
    renderHome();
    try {
      if (!state.javaAvailable) {
        log("INFO", "Installing Java...");
        await api("install", "POST", {});
      }
      if (!state.jarAvailable) {
        log("INFO", "Downloading the game...");
        await api("download", "POST", {});
      }
      await refreshStatus();
      await launch("game");
    } catch (error) { log("ERROR", error.message); }
    finally {
      state.busy = false;
      renderHome();
    }
  }

  async function loadLatestCommit() {
    try {
      const response = await fetch("https://api.github.com/repos/TerAlone6300/Backroom-Game-Launcher/commits?per_page=1");
      if (!response.ok) throw new Error(`GitHub ${response.status}`);
      const [latest] = await response.json();
      const [title, ...body] = latest.commit.message.split("\n");
      const days = Math.floor((Date.now() - new Date(latest.commit.author.date)) / 86400000);
      $("#commit-title").textContent = title;
      $("#commit-meta").textContent = `${latest.sha.slice(0, 7)} • ${days < 1 ? "today" : days === 1 ? "1 day ago" : `${days} days ago`}`;
      const text = body.join(" ").trim();
      $("#commit-msg").textContent = text;
      $("#commit-msg").hidden = !text;
    } catch (error) {
      $("#commit-title").textContent = "Couldn't load the latest commit";
    }
  }

  function now() {
    return new Date().toLocaleTimeString("en-GB", { hour12: false });
  }

  // Game output arrives as plain text: color each line by the level it mentions.
  function renderRaw(out, content) {
    const frag = document.createDocumentFragment();
    content.split("\n").forEach((line) => {
      const ln = document.createElement("span");
      const lv = /\b(ERROR|SEVERE|FATAL|Exception)\b/.test(line) ? "error" : /\bWARN(ING)?\b/.test(line) ? "warn" : "info";
      ln.className = `ln lv-${lv}`;
      ln.textContent = line;
      frag.append(ln);
    });
    out.replaceChildren(frag);
  }

  function log(level, msg) {
    const lv = level.toLowerCase();
    const el = $("#console-out");
    const ln = document.createElement("span");
    ln.className = `ln lv-${lv}`;
    const ts = document.createElement("span");
    ts.className = "ts";
    ts.textContent = `[${now()}]`;
    const tag = document.createElement("span");
    tag.className = "lv";
    tag.textContent = `[${level}]`;
    ln.append(ts, " ", tag, ` ${msg}`);
    el.append(ln);
    if ($("#auto-scroll")?.checked) el.scrollTop = el.scrollHeight;
    const act = $("#activity-list");
    if (act) {
      const li = document.createElement("li");
      li.className = `lv-${lv}`;
      const t2 = document.createElement("span");
      t2.className = "ts";
      t2.textContent = `[${now()}]`;
      li.append(t2, ` ${msg}`);
      act.prepend(li);
      while (act.children.length > 8) act.lastChild.remove();
    }
  }


  function setProcess(status) {
    state.process = status;
    const map = {
      stopped: { text: "Stopped", cls: "status stopped" },
      starting: { text: "Starting", cls: "status running" },
      running: { text: "Running", cls: "status running" },
      crashed: { text: "Crashed", cls: "status error" },
    };
    const s = map[status] || map.stopped;
    const el = $("#console-state");
    if (el) {
      el.className = s.cls;
      el.textContent = s.text;
    }
  }

  function showView(name) {
    $$(".view").forEach((v) => v.classList.toggle("active", v.id === `view-${name}`));
    $$(".nav-item").forEach((b) => b.classList.toggle("active", b.dataset.view === name));
  }

  $$(".nav-item").forEach((btn) => {
    btn.addEventListener("click", () => showView(btn.dataset.view));
  });

  $$("[data-goto]").forEach((btn) => {
    btn.addEventListener("click", () => showView(btn.dataset.goto));
  });

  async function launch(kind) {
    state.mode = kind;
    const serverBox = $("#server-cmd-box");
    if (serverBox) serverBox.hidden = kind !== "server";
    showView("console");
    setProcess("starting");
    try {
      await api("start", "POST", { mode: kind });
      setProcess("running");
      log("INFO", kind === "server" ? "Backrooms server process started" : "Backrooms game process started");
    } catch (error) {
      setProcess("crashed");
      log("ERROR", error.message);
    }
  }

  $("#btn-launch-game")?.addEventListener("click", playFromHome);
  $$(".btn-play-game").forEach((b) => b.addEventListener("click", () => launch("game")));
  $("#btn-start-server")?.addEventListener("click", () => launch("server"));

  $("#btn-terminate")?.addEventListener("click", async () => {
    if (state.process === "stopped") {
      log("WARN", "No process is running");
      return;
    }
    try {
      await api("stop", "POST", {});
      setProcess("stopped");
      log("INFO", "Process terminated");
    } catch (error) { log("ERROR", error.message); }
  });

  $("#btn-clear-log")?.addEventListener("click", () => {
    $("#console-out").textContent = "";
  });

  $("#btn-send-cmd")?.addEventListener("click", async () => {
    const input = $("#server-cmd");
    const cmd = input.value.trim();
    if (!cmd) return;
    try {
      await api("command", "POST", { command: cmd });
      log("INFO", `> ${cmd}`);
      input.value = "";
    } catch (error) { log("ERROR", error.message); }
  });

  $("#btn-download").addEventListener("click", async () => {
    const button = $("#btn-download");
    const status = $("#dl-status");
    button.disabled = true;
    status.textContent = "Checking the latest release…";
    try {
      const result = await api("download", "POST", {});
      status.textContent = result.updated ? `Installed ${result.tag}` : `Already up to date (${result.tag})`;
      log("INFO", status.textContent);
      if (result.note) log("INFO", result.note);
    } catch (error) {
      status.textContent = error.message;
      log("ERROR", error.message);
    } finally {
      button.disabled = false;
      await refreshStatus();
    }
  });

  $("#btn-install-runtime").addEventListener("click", async () => {
    log("INFO", "Installing the latest Temurin LTS runtime...");
    showView("console");
    try {
      const result = await api("install", "POST", {});
      log("INFO", `Runtime installed: ${result.version}`);
      await refreshStatus();
    } catch (error) { log("ERROR", error.message); }
  });

  const jvmArgs = () => $("#set-jvm").value.split("\n").map((a) => a.trim()).filter(Boolean);
  const forms = {
    host: () => ({ host: $("#set-host").value.trim() }),
    port: () => ({ serverPort: Number($("#set-port").value) }),
    java: () => ({ javaPath: $("#set-java").value.trim() }),
  };
  $$("[data-save]").forEach((b) => b.addEventListener("click", () => save(forms[b.dataset.save]())));
  $("#btn-save-settings").addEventListener("click", () =>
    save({ memoryMB: Number($("#set-max-mem").value), jvmArgs: jvmArgs() }));
  $("#btn-restore").addEventListener("click", () => save({ memoryMB: 2048, jvmArgs: ["-XX:+UseG1GC"] }));

  $$("[data-open]").forEach((b) => b.addEventListener("click", async () => {
    try { await api("open", "POST", { target: b.dataset.open }); }
    catch (error) { log("ERROR", error.message); }
  }));

  $$(".chip").forEach((chip) => {
    chip.addEventListener("click", () => {
      $$(".chip").forEach((c) => c.classList.remove("active"));
      chip.classList.add("active");
      $("#console-out").dataset.filter = chip.dataset.f;
    });
  });


  // Theme: System follows the OS; Dark/Light are explicit.
  const themeSel = $("#set-theme");
  const media = window.matchMedia("(prefers-color-scheme: light)");
  function applyTheme(choice) {
    const resolved = choice === "System" ? (media.matches ? "light" : "dark") : choice.toLowerCase();
    document.documentElement.dataset.theme = resolved;
  }
  const savedTheme = localStorage.getItem("theme") || "System";
  themeSel.value = savedTheme;
  applyTheme(savedTheme);
  themeSel.addEventListener("change", () => {
    localStorage.setItem("theme", themeSel.value);
    applyTheme(themeSel.value);
  });
  media.addEventListener("change", () => {
    if (themeSel.value === "System") applyTheme("System");
  });

  // Accent color: one value tints buttons, highlights, and tags everywhere.
  const swatches = $$("#set-accent .swatch");
  function applyAccent(name) {
    document.documentElement.dataset.accent = name;
    swatches.forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.accent === name)));
  }
  applyAccent(localStorage.getItem("accent") || "indigo");
  swatches.forEach((b) =>
    b.addEventListener("click", () => {
      localStorage.setItem("accent", b.dataset.accent);
      applyAccent(b.dataset.accent);
    })
  );

  // Command menu (Ctrl/Cmd+K) and number-key navigation
  const viewOrder = ["overview", "game", "server", "downloads", "runtime", "console", "settings"];
  const viewNames = ["Overview", "Games", "Servers", "Downloads", "Java", "Console", "Settings"];
  const commands = [
    ...viewOrder.map((v, i) => ({ label: `Go to ${viewNames[i]}`, hint: String(i + 1), run: () => showView(v) })),
    { label: "Launch game", run: () => $("#btn-launch-game").click() },
    { label: "Start server", run: () => $("#btn-start-server").click() },
    { label: "Terminate process", run: () => $("#btn-terminate").click() },
    { label: "Clear console", run: () => $("#btn-clear-log").click() },
    { label: "Download game JAR", run: () => { showView("downloads"); $("#btn-download").click(); } },
    { label: "Install Java", run: () => $("#btn-install-runtime").click() },
  ];
  const palette = $("#palette");
  const pInput = $("#palette-input");
  const pList = $("#palette-list");
  let pMatches = [];
  let pSel = 0;

  function renderPalette() {
    const q = pInput.value.trim().toLowerCase();
    pMatches = commands.filter((c) => c.label.toLowerCase().includes(q));
    pSel = Math.min(pSel, Math.max(pMatches.length - 1, 0));
    pList.innerHTML = "";
    if (!pMatches.length) {
      const li = document.createElement("li");
      li.className = "none";
      li.textContent = "No matching commands";
      pList.append(li);
      return;
    }
    pMatches.forEach((c, i) => {
      const li = document.createElement("li");
      li.setAttribute("role", "option");
      if (i === pSel) li.className = "sel";
      li.innerHTML = `<span></span><kbd></kbd>`;
      li.firstChild.textContent = c.label;
      li.lastChild.textContent = c.hint || "";
      li.addEventListener("click", () => runPalette(i));
      pList.append(li);
    });
  }
  function openPalette() {
    pInput.value = "";
    pSel = 0;
    palette.hidden = false;
    renderPalette();
    pInput.focus();
  }
  function closePalette() { palette.hidden = true; }
  function runPalette(i) {
    const c = pMatches[i];
    closePalette();
    if (c) c.run();
  }
  pInput.addEventListener("input", () => { pSel = 0; renderPalette(); });
  pInput.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") { e.preventDefault(); pSel = Math.min(pSel + 1, pMatches.length - 1); renderPalette(); }
    else if (e.key === "ArrowUp") { e.preventDefault(); pSel = Math.max(pSel - 1, 0); renderPalette(); }
    else if (e.key === "Enter") { e.preventDefault(); runPalette(pSel); }
  });
  palette.addEventListener("click", (e) => { if (e.target === palette) closePalette(); });
  $("#btn-palette").addEventListener("click", openPalette);

  document.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      palette.hidden ? openPalette() : closePalette();
      return;
    }
    if (e.key === "Escape") {
      if (!palette.hidden) closePalette();
      else $$(".modal").forEach((m) => { m.hidden = true; });
      return;
    }
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName);
    if (!typing && !e.ctrlKey && !e.metaKey && !e.altKey && /^[1-7]$/.test(e.key)) {
      showView(viewOrder[Number(e.key) - 1]);
    }
  });

  log("INFO", "Launcher initialized");
  loadLatestCommit();
  refreshStatus();
  setInterval(async () => {
    try {
      const result = await api("logs");
      const out = $("#console-out");
      const content = result.content || "";
      if (content && !out.dataset.lastLogContent) out.dataset.lastLogContent = content;
      else if (content && content !== out.dataset.lastLogContent) {
        renderRaw(out, content);
        out.dataset.lastLogContent = content;
        if ($("#auto-scroll")?.checked) out.scrollTop = out.scrollHeight;
      }
      await refreshStatus();
    } catch (error) { /* the WebView may still be starting */ }
  }, 1500);
})();
