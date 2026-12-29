// cleanTerminalText 去除 ANSI/OSC 控制序列与不可打印控制字符，并折叠行内回车重绘。
// 纯函数，UMD：渲染进程走 <script>，node 判据走 require。
((root, factory) => {
  if (typeof module === "object" && module.exports) {
    module.exports = factory();
  } else {
    root.TerminalText = factory();
  }
})(typeof self === "undefined" ? this : self, () => {
  function cleanTerminalText(s) {
    if (!s) return "";
    return String(s)
      .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, "")
      .replace(/\x1b\[[0-?]*[ -/]*[@-~]/g, "")
      .replace(/\x1b[@-_]/g, "")
      .replace(/\r\n/g, "\n")
      .replace(/\r/g, "")
      .replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/g, "")
      .replace(/[\u200b\u200c\u200d\ufeff]/g, "");
  }
  return { cleanTerminalText: cleanTerminalText };
});
