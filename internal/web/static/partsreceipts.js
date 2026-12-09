// Parts receipts on the job form and on a job's parts receipts. He picks
// files with the button or drags them anywhere onto the page. The browser
// leaves out a file that isn't a JPEG, PNG, HEIC or PDF file by its content
// or is over 25 MB, and one that would take the files on one save past what
// the app takes in one form, and says so. The limits and reasons come from
// the server, on the file field, so both say the same. The server checks
// every file again.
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
  const heicBrands = ["heic", "heix", "heim", "heis", "hevc", "hevx"];
  // The browser can show these small before sending. It can't show HEIC.
  const shown = ["image/jpeg", "image/png"];
  let chosen = [];
  let taking = Promise.resolve();

  // A file's first bytes say what it is, whatever its name or the type the
  // browser guesses from the name. The server looks for the same ones, in
  // the partsreceipts package.
  async function kindOf(file) {
    const bytes = await file.slice(0, 64).arrayBuffer().catch(() => new ArrayBuffer(0));
    // One character for each byte, to compare the bytes as text.
    const head = String.fromCharCode(...new Uint8Array(bytes));
    if (head.startsWith("%PDF-")) return "application/pdf";
    if (head.startsWith("\xFF\xD8\xFF")) return "image/jpeg";
    if (head.startsWith("\x89PNG\r\n\x1a\n")) return "image/png";
    // An HEIC file starts with an ftyp box: its size, "ftyp", the major
    // brand, a version, then the compatible brands, four bytes each.
    if (head.length < 16 || head.slice(4, 8) !== "ftyp") return "";
    let size = new DataView(bytes).getUint32(0);
    if (size < 16 || size > head.length) size = head.length;
    const brands = [head.slice(8, 12)];
    for (let i = 16; i + 4 <= size; i += 4) brands.push(head.slice(i, i + 4));
    return brands.some((brand) => heicBrands.includes(brand)) ? "image/heic" : "";
  }

  // say shows what the browser left out, or nothing.
  function say(text) {
    left.textContent = text;
    left.hidden = !text;
  }

  // Sending at once loads the page again, so what the browser left out of
  // that upload waits in this tab for the next page to show.
  const leftKey = "garage-left-out " + form.action;
  if (sendAtOnce) {
    say(sessionStorage.getItem(leftKey) || "");
    sessionStorage.removeItem(leftKey);
  }

  async function take(files) {
    const kinds = await Promise.all(files.map(kindOf));
    const messages = [];
    let total = chosen.reduce((sum, {file}) => sum + file.size, 0);
    for (const [i, file] of files.entries()) {
      const kind = kinds[i];
      let why = "";
      if (!kind) why = limits.unsupported;
      else if (file.size > maxSize) why = limits.tooBig;
      else if (total + file.size > maxChosen) why = limits.tooMuch;
      if (why) {
        messages.push("Left out " + file.name + ": " + why + ".");
        continue;
      }
      chosen.push({file, kind});
      total += file.size;
    }
    say(messages.join(" "));
    keep();
    if (sendAtOnce && chosen.length) {
      sessionStorage.setItem(leftKey, left.textContent);
      form.submit();
    }
  }

  // Finish checking one selection before adding the next.
  function queue(files) {
    taking = taking.then(() => take(files));
  }

  // keep puts the chosen files in the file field, which is what the form
  // sends, and lists them, each small with its name.
  let pictures = [];
  function keep() {
    const files = new DataTransfer();
    for (const {file} of chosen) files.items.add(file);
    input.files = files.files;
    if (!list) return;
    for (const url of pictures) URL.revokeObjectURL(url);
    pictures = [];
    list.replaceChildren();
    if (!chosen.length) {
      list.textContent = hint;
      return;
    }
    chosen.forEach(({file, kind}, i) => {
      const chip = document.createElement("span");
      chip.className = "fchip";
      if (shown.includes(kind)) {
        const picture = document.createElement("img");
        picture.alt = "";
        picture.src = URL.createObjectURL(file);
        pictures.push(picture.src);
        chip.append(picture);
      } else {
        const badge = document.createElement("span");
        badge.className = "badge";
        badge.textContent = kind === "application/pdf" ? "PDF" : "HEIC";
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
  input.addEventListener("change", () => queue([...input.files]));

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
    queue([...e.dataTransfer.files]);
  });
})();
