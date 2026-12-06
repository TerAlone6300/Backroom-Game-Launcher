(() => {
  const $ = (sel, root = document) => root.querySelector(sel);
  const $$ = (sel, root = document) => [...root.querySelectorAll(sel)];

  const state = {
    process: "stopped", // stopped | running | starting
    mode: "game", // game | server
    memory: 4096,
  };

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

  function launch(kind) {
    state.mode = kind;
    const serverBox = $("#server-cmd-box");
    if (serverBox) serverBox.hidden = kind !== "server";
    showView("console");
    setProcess("starting");
    log("INFO", kind === "server" ? "Starting Backroom dedicated server..." : "Starting Backroom...");
    log("INFO", "Java runtime: OpenJDK 21");
    log("INFO", `Memory: ${state.memory} MB`);
    setTimeout(() => {
      setProcess("running");
      log("INFO", kind === "server" ? "Server process started" : "Game process started");
      if (kind === "server") log("INFO", "Listening for connections");
    }, 600);
  }

  $("#btn-launch-game")?.addEventListener("click", () => launch("game"));
  $$(".btn-play-game").forEach((b) => b.addEventListener("click", () => launch("game")));
  $("#btn-start-server")?.addEventListener("click", () => launch("server"));

  $("#btn-terminate")?.addEventListener("click", () => {
    if (state.process === "stopped") {
      log("WARN", "No process is running");
      return;
    }
    log("INFO", "Terminating process...");
    setProcess("stopped");
    log("INFO", "Process terminated");
  });

  $("#btn-clear-log")?.addEventListener("click", () => {
    $("#console-out").textContent = "";
  });

  $("#btn-send-cmd")?.addEventListener("click", () => {
    const input = $("#server-cmd");
    const cmd = input.value.trim();
    if (!cmd) return;
    log("INFO", `> ${cmd}`);
    input.value = "";
  });

  $("#btn-download")?.addEventListener("click", () => {
    const active = $("#active-download");
    const empty = $("#dl-empty");
    const bar = $("#dl-bar");
    const pct = $("#dl-pct");
    const size = $("#dl-size");
    const name = ($("#dl-name")?.value || "backroom") + ".jar";
    $("#dl-file").textContent = name;
    active.hidden = false;
    empty.hidden = true;
    let p = 0;
    const total = 20;
    const timer = setInterval(() => {
      p += 8 + Math.random() * 10;
      if (p >= 100) {
        p = 100;
        clearInterval(timer);
        active.hidden = true;
        empty.hidden = false;
        const hist = $("#dl-history");
        const li = document.createElement("li");
        li.innerHTML = `<span>${name}</span><span class="tag">Completed</span>`;
        hist.prepend(li);
        log("INFO", `Download completed: ${name}`);
      }
      bar.style.width = `${p}%`;
      pct.textContent = `${Math.floor(p)}%`;
      size.textContent = `${((total * p) / 100).toFixed(1)} MB / ${total} MB`;
    }, 180);
    log("INFO", `Download started: ${name}`);
  });

  $("#btn-install-runtime")?.addEventListener("click", () => {
    const ver = $("#rt-version")?.value || "21";
    log("INFO", `Installing Eclipse Temurin ${ver}...`);
    showView("console");
    setTimeout(() => {
      log("INFO", `Eclipse Temurin ${ver} installed`);
      $("#sb-java").textContent = `Temurin ${ver}`;
      $("#ov-java").textContent = `Temurin ${ver}`;
      $("#ov-runtime-name").textContent = `Eclipse Temurin ${ver}`;
    }, 500);
  });

  $("#btn-save-settings")?.addEventListener("click", () => {
    const max = Number($("#set-max-mem")?.value || 4096);
    state.memory = max;
    $("#ov-memory").textContent = String(max);
    log("INFO", "Settings saved");
    showView("overview");
  });

  $$(".chip").forEach((chip) => {
    chip.addEventListener("click", () => {
      $$(".chip").forEach((c) => c.classList.remove("active"));
      chip.classList.add("active");
    });
  });

  log("INFO", "Launcher initialized");
  log("INFO", "OpenJDK 21 detected");
  log("INFO", "Backroom profile is ready");
})();
