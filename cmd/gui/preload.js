const { contextBridge, ipcRenderer } = require("electron");

contextBridge.exposeInMainWorld("homeagent", {
  // openExternal：交给系统浏览器打开（主进程侧限制为 http/https）。
  // 目前渲染进程无调用方（反代入口走 openServiceUi → window.open）。
  openExternal: (url) => ipcRenderer.invoke("openExternal", url),
  win: {
    minimize: () => ipcRenderer.invoke("window:minimize"),
    // 拖拽：自实现（不用 -webkit-app-region，它会吞掉按钮命中）
    dragStart: () => ipcRenderer.invoke("window:dragStart"),
    dragEnd: () => ipcRenderer.invoke("window:dragEnd"),
    toggleMaximize: () => ipcRenderer.invoke("window:toggleMaximize"),
    close: () => ipcRenderer.invoke("window:close"),
  },
  connections: {
    list: () => ipcRenderer.invoke("connections:list"),
    add: (conn) => ipcRenderer.invoke("connections:add", conn),
    update: (id, updates) =>
      ipcRenderer.invoke("connections:update", { id, updates }),
    delete: (id) => ipcRenderer.invoke("connections:delete", id),
    setCurrent: (id) => ipcRenderer.invoke("connections:setCurrent", id),
  },
  cli: {
    request: (socketPath, apiKey, line) =>
      ipcRenderer.invoke("cli:request", { socketPath, apiKey, line }),
  },
  webui: {
    setAuth: (url, cookie, headers, username, password) =>
      ipcRenderer.invoke("webui:setAuth", {
        url,
        cookie,
        headers,
        username,
        password,
      }),
    openLogin: (url, username, password) =>
      ipcRenderer.invoke("webui:openLogin", { url, username, password }),
    onLoginResult: (cb) =>
      ipcRenderer.on("webui:login-result", (_e, d) => cb(d)),
  },
  cacheBg: (src) => ipcRenderer.invoke("bg:cache", { src }),
  analyzeBg: (src) => ipcRenderer.invoke("bg:analyze", { src }),
  log: (m) => ipcRenderer.invoke("log:r", m),
  notify: {
    show: (payload) => ipcRenderer.invoke("notify:show", payload),
    supported: () => ipcRenderer.invoke("notify:supported"),
    onClicked: (cb) => ipcRenderer.on("notify:clicked", (_e, d) => cb(d)),
  },
  prefs: {
    get: () => ipcRenderer.invoke("prefs:get"),
    set: (p) => ipcRenderer.invoke("prefs:set", p),
  },
  pet: {
    list: () => ipcRenderer.invoke("pet:list"),
    setConfig: (patch) => ipcRenderer.invoke("pet:set", patch),
    state: (s, agentId) => ipcRenderer.invoke("pet:state", s, agentId),
    syncAgents: (agents, rootId) =>
      ipcRenderer.invoke("pet:sync-agents", agents, rootId),
    previewState: (s) => ipcRenderer.invoke("pet:preview-state", s),
    importFolder: () => ipcRenderer.invoke("pet:import-folder"),
    importZip: () => ipcRenderer.invoke("pet:import-zip"),
    onOpenSettings: (cb) => ipcRenderer.on("pet:open-settings", () => cb()),
  },
  device: {
    identity: () => ipcRenderer.invoke("device:identity"),
  },
  deviceBridge: {
    get: () => ipcRenderer.invoke("device-bridge:get"),
    set: (cfg) => ipcRenderer.invoke("device-bridge:set", cfg),
    setAuthorized: (auth) =>
      ipcRenderer.invoke("device-bridge:setAuthorized", auth),
  },
  displays: {
    list: () => ipcRenderer.invoke("displays:list"),
  },
  audio: {
    list: () => ipcRenderer.invoke("audio:list"),
  },
});
