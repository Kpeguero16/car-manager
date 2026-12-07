// Parts receipts on the job form and on a job's parts receipts. He picks
// files with the button or drags them anywhere onto the page. The browser
// leaves out a file that isn't a JPEG, PNG or HEIC photo or is over 25 MB,
// and one that would take the files on one save past what the app takes in
// one form, and says so. The server checks every file again. On the job
// form the files wait, shown by name, until he saves the job. On a job's
// parts receipts they are sent at once.
(function () {
  const input = document.querySelector('input[type="file"][name="parts_receipt"]');
  if (!input) return;
  const form = input.form;
  const list = form.querySelector("[data-files]");
  const left = form.querySelector("[data-left]");
  const hint = list ? list.textContent : "";
  const sendAtOnce = form.id === "parts-receipts";
  const maxSize = 25 * 1024 * 1024;
  // The server refuses a form over 250 MB, which would lose the job he
  // typed, so the files stay well under it.
  const maxTotal = 240 * 1024 * 1024;
  const types = ["image/jpeg", "image/png", "image/heic", "image/heif"];
  const names = /\.(jpe?g|png|heic|heif)$/i;
  let chosen = [];

  // problem says why the browser leaves the file out, or "" when it may go.
  // Some computers give an HEIC photo no type, so its name counts then.
  function problem(file) {
    const known = types.includes(file.type) || (!file.type && names.test(file.name));
    if (!known) return "it isn't a JPEG, PNG or HEIC photo";
    if (file.size > maxSize) return "it is over 25 MB";
    return "";
  }

  function take(files) {
    const messages = [];
    let total = chosen.reduce((sum, file) => sum + file.size, 0);
    for (const file of files) {
      let why = problem(file);
      if (!why && total + file.size > maxTotal) {
        why = "the files on one save can't add up to more than 240 MB, so add it later";
      }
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
  // sends, and lists them by name.
  function keep() {
    const files = new DataTransfer();
    for (const file of chosen) files.items.add(file);
    input.files = files.files;
    if (!list) return;
    list.replaceChildren();
    if (!chosen.length) {
      list.textContent = hint;
      return;
    }
    chosen.forEach((file, i) => {
      const chip = document.createElement("span");
      chip.className = "fchip";
      const name = document.createElement("span");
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
