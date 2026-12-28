const { contextBridge, ipcRenderer } = require('electron');

contextBridge.exposeInMainWorld('wolf', {
  openExternal: (url) => ipcRenderer.invoke('wolf:open-external', url),
  copyText: (text) => ipcRenderer.invoke('wolf:copy', text),
  notify: (title, body) => ipcRenderer.invoke('wolf:notify', title, body),
});
