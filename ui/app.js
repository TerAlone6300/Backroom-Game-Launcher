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
    memory: 2048,
  };

  async function refreshStatus() {
    try {
      const s = await api("status");
      state.memory = s.memoryMB || state.memory;
      $("#ov-memory").textContent = String(state.memory);
      $("#set-max-mem").value = String(state.memory);
      $("#sb-java").textContent = s.javaAvailable ? s.javaVersion : "Not installed";
      $("#ov-runtime-name").textContent = s.javaAvailable ? s.javaVersion : "Not installed";
      $("#sb-ready").textContent = s.jarAvailable ? "Game ready" : "Download required";
      if (s.running) setProcess("running");
    } catch (error) { log("ERROR", error.message); }
  }

  function now() {
    return new Date().toLocaleTimeString("en-GB", { hour12: false });
  }

  function log(level, msg) {
    const el = $("#console-out");
    el.textContent += `[${now()}] [${level}] ${msg}\n`;
    if ($("#auto-scroll")?.checked) el.scrollTop = el.scrollHeight;
    const act = $("#activity-list");
    if (act) {
      const li = document.createElement("li");
      li.innerHTML = `<span class="ts">[${now()}]</span> ${msg}`;
      act.prepend(li);
      while (act.children.length > 8) act.lastChild.remove();
    }
  }

  function setProcess(status) {
    state.process = status;
    const map = {
      stopped: { text: "● STOPPED", cls: "status stopped" },
      starting: { text: "● STARTING", cls: "status running" },
      running: { text: "● RUNNING", cls: "status running" },
      crashed: { text: "● CRASHED", cls: "status error" },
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

  $$("[data-open-modal]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const m = document.getElementById(`modal-${btn.dataset.openModal}`);
      if (m) m.hidden = false;
    });
  });
  $$("[data-close-modal]").forEach((btn) => {
    btn.addEventListener("click", () => {
      btn.closest(".modal").hidden = true;
    });
  });
  $("#modal-game-config")?.addEventListener("click", (e) => {
    if (e.target.id === "modal-game-config") e.target.hidden = true;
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

  $("#btn-launch-game")?.addEventListener("click", () => launch("game"));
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

  $("#btn-download")?.addEventListener("click", async () => {
    const active = $("#active-download");
    const empty = $("#dl-empty");
    active.hidden = false;
    empty.hidden = true;
    $("#dl-file").textContent = "Backrooms JAR";
    log("INFO", "Downloading the latest official Backrooms release...");
    try {
      const result = await api("download", "POST", {});
      const li = document.createElement("li");
      li.textContent = `${result.tag} · ${result.path}`;
      $("#dl-history").prepend(li);
      log("INFO", `Download completed: ${result.tag}`);
    } catch (error) { log("ERROR", error.message); }
    finally { active.hidden = true; empty.hidden = false; await refreshStatus(); }
  });

  $("#btn-install-runtime")?.addEventListener("click", async () => {
    log("INFO", "Installing the latest Temurin LTS runtime...");
    showView("console");
    try {
      const result = await api("install", "POST", {});
      log("INFO", `Runtime installed: ${result.version}`);
      await refreshStatus();
    } catch (error) { log("ERROR", error.message); }
  });

  $("#btn-save-settings")?.addEventListener("click", async () => {
    const max = Number($("#set-max-mem")?.value || 2048);
    try {
      await api("settings", "PUT", { memoryMB: max });
      state.memory = max;
      $("#ov-memory").textContent = String(max);
      log("INFO", "Settings saved");
      showView("overview");
    } catch (error) { log("ERROR", error.message); }
  });

  $$(".chip").forEach((chip) => {
    chip.addEventListener("click", () => {
      $$(".chip").forEach((c) => c.classList.remove("active"));
      chip.classList.add("active");
    });
  });

  log("INFO", "Launcher initialized");
  refreshStatus();
  setInterval(async () => {
    try {
      const result = await api("logs");
      const out = $("#console-out");
      const content = result.content || "";
      if (content && !out.dataset.lastLogContent) out.dataset.lastLogContent = content;
      else if (content && content !== out.dataset.lastLogContent) {
        out.textContent = content;
        out.dataset.lastLogContent = content;
        if ($("#auto-scroll")?.checked) out.scrollTop = out.scrollHeight;
      }
      await refreshStatus();
    } catch (error) { /* the WebView may still be starting */ }
  }, 1500);
})();
