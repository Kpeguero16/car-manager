// Parts receipts on the job form and on a job's parts receipts. He picks
// files with the button or drags them anywhere onto the page. The browser
// leaves out a file that isn't a JPEG, PNG, HEIC or PDF file or is over 25 MB,
// and one that would take the files on one save past what the app takes in
// one form, and says so. The limits and reasons come from the server, on
// the file field, so both say the same. The server checks every file again.
// On the job form the files wait, shown small with their names, until he
// saves the job. On a job's parts receipts they are sent at once.
(function () {
  const input = document.querySelector('input[type="file"][name="parts_receipt"]');
  if (!input) return;
  const form = input.form;
  const list = form.querySelector("[data-files]");
  const left = form.querySelector("[data-left]");
  const hint = list ? list.textContent : "";
  const sendAtOnce = form.id === "parts-receipts";
  const limits = input.dataset;
  const maxSize = Number(limits.maxSize);
  const maxChosen = Number(limits.maxChosen);
  // The accept list holds media types, like image/png, and endings, like
  // .heic.
  const accepted = input.accept.split(",");
  const types = accepted.filter((a) => !a.startsWith("."));
  const endings = accepted.filter((a) => a.startsWith("."));
  // The browser can show these small before sending. It can't show HEIC.
  const shown = ["image/jpeg", "image/png"];
  let chosen = [];

  // problem says why the browser leaves the file out, or "" when it may go.
  // Some computers give an HEIC photo no type, so its name counts then.
  function problem(file) {
    const name = file.name.toLowerCase();
    const known = types.includes(file.type) || (!file.type && endings.some((e) => name.endsWith(e)));
    if (!known) return limits.unsupported;
    if (file.size > maxSize) return limits.tooBig;
    return "";
  }

  function take(files) {
    const messages = [];
    let total = chosen.reduce((sum, file) => sum + file.size, 0);
    for (const file of files) {
      let why = problem(file);
      if (!why && total + file.size > maxChosen) why = limits.tooMuch;
      if (why) {
        messages.push("Left out " + file.name + ": " + why + ".");
        continue;
      }
      chosen.push(file);
      total += file.size;
    }
    left.textContent = messages.join(" ");
    left.hidden = !messages.length;
    keep();
    if (sendAtOnce && chosen.length) form.submit();
  }

  // keep puts the chosen files in the file field, which is what the form
  // sends, and lists them, each small with its name.
  let pictures = [];
  function keep() {
    const files = new DataTransfer();
    for (const file of chosen) files.items.add(file);
    input.files = files.files;
    if (!list) return;
    for (const url of pictures) URL.revokeObjectURL(url);
    pictures = [];
    list.replaceChildren();
    if (!chosen.length) {
      list.textContent = hint;
      return;
    }
    chosen.forEach((file, i) => {
      const chip = document.createElement("span");
      chip.className = "fchip";
      if (shown.includes(file.type)) {
        const picture = document.createElement("img");
        picture.alt = "";
        picture.src = URL.createObjectURL(file);
        pictures.push(picture.src);
        chip.append(picture);
      } else {
        const badge = document.createElement("span");
        badge.className = "badge";
        badge.textContent = file.type === "application/pdf" || file.name.toLowerCase().endsWith(".pdf") ? "PDF" : "HEIC";
        chip.append(badge);
      }
      const name = document.createElement("span");
      name.className = "fname";
      name.textContent = file.name;
      const remove = document.createElement("button");
      remove.type = "button";
      remove.setAttribute("aria-label", "Remove " + file.name);
      remove.textContent = "×";
      remove.addEventListener("click", () => {
        chosen.splice(i, 1);
        keep();
      });
      chip.append(name, remove);
      list.append(chip);
    });
  }

  // The dialog gives only the files just picked, so they join the ones
  // chosen before.
  input.addEventListener("change", () => take([...input.files]));

  // A file dropped anywhere on the page joins the form, rather than the
  // browser opening it in place of the app.
  const hasFiles = (e) => e.dataTransfer && [...e.dataTransfer.types].includes("Files");
  document.addEventListener("dragover", (e) => {
    if (!hasFiles(e)) return;
    e.preventDefault();
    form.classList.add("drag");
  });
  document.addEventListener("dragleave", (e) => {
    if (!e.relatedTarget) form.classList.remove("drag");
  });
  document.addEventListener("drop", (e) => {
    if (!hasFiles(e)) return;
    e.preventDefault();
    form.classList.remove("drag");
    take([...e.dataTransfer.files]);
  });
})();
