// 桌宠透明窗口的隔离预加载脚本：只暴露最小 IPC 面。
const { contextBridge, ipcRenderer } = require("electron");

contextBridge.exposeInMainWorld("petAPI", {
  getData: () => ipcRenderer.invoke("pet:window-data"),
  onState: (cb) => ipcRenderer.on("pet:state", (_e, s) => cb(s)),
  dragStart: (p) => ipcRenderer.invoke("pet:drag-start", p),
  dragMove: (p) => ipcRenderer.send("pet:drag-move", p),
  dragEnd: (i) => ipcRenderer.invoke("pet:drag-end", i),
  click: () => ipcRenderer.invoke("pet:click"),
  showMain: () => ipcRenderer.invoke("pet:show-main"),
  menu: () => ipcRenderer.invoke("pet:menu"),
});
