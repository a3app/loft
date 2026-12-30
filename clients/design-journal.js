// Only the sample lines displayed in the prototype are copied or exported.
function wireJournal(root, { empty = "", copied = "", filename }) {
  const log = root.querySelector(".log");
  const copy = root.querySelector('[data-log="copy"]');
  const original = copy.innerHTML;
  let timer;
  function reset() {
    clearTimeout(timer);
    copy.innerHTML = original;
    copy.classList.remove("done");
  }
  copy.onclick = async () => {
    if (log.classList.contains("empty")) return;
    try {
      await navigator.clipboard.writeText(log.textContent);
    } catch {
      // Allow manual copying when clipboard access is blocked.
      if (log.isConnected) window.getSelection().selectAllChildren(log);
      return;
    }
    if (copied && !log.classList.contains("empty")) {
      reset();
      copy.innerHTML = copied;
      copy.classList.add("done");
      timer = setTimeout(reset, 1500);
    }
  };
  root.querySelector('[data-log="export"]').onclick = () => {
    if (log.classList.contains("empty")) return;
    const link = document.createElement("a");
    link.href = URL.createObjectURL(new Blob([log.textContent], { type: "text/plain;charset=utf-8" }));
    link.download = filename();
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  };
  root.querySelector('[data-log="clear"]').onclick = () => {
    reset();
    log.textContent = empty;
    log.classList.add("empty");
  };
}
