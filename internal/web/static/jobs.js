// The job form on a vehicle's page and on "All jobs". The mechanic adds
// services by typing part of a name and pressing Enter, and removes one with
// its × or with Backspace in the empty box. Each picked service is a hidden
// "service" field, in the order he added them. Spent and charged hold the
// sums of the picked services' amounts until he types in one, and after that
// the app leaves that field alone. A service removed from the price list is
// not suggested, and typing its whole name still fills in its amounts.
(function () {
  const form = document.getElementById("job-form");
  const box = document.getElementById("service");
  const picked = document.getElementById("picked");
  if (!form || !box || !picked) return;
  const options = [...document.querySelectorAll("#services option")];
  const removed = [...document.querySelectorAll("#removed-services option")];
  const amounts = ["spent", "charged"];

  const cents = (text) => Math.round(parseFloat(text) * 100) || 0;
  const pickedNames = () =>
    [...picked.querySelectorAll('input[name="service"]')].map((i) => i.value);
  const same = (a, b) => a.toLowerCase() === b.toLowerCase();
  const isPicked = (name) => pickedNames().some((n) => same(n, name));
  const onList = (name) =>
    options.find((o) => same(o.value, name)) || removed.find((o) => same(o.value, name));

  // fill puts the sums in each amount he has not typed in. A service that
  // is not on the price list yet counts as zero. It also takes the picked
  // services out of the browser's suggestions.
  function fill() {
    const names = pickedNames();
    for (const o of options) o.disabled = isPicked(o.value);
    for (const field of amounts) {
      if (form.elements[field + "_typed"].value) continue;
      let sum = 0;
      for (const name of names) {
        const o = onList(name);
        if (o) sum += cents(o.dataset[field]);
      }
      form.elements[field].value = sum ? (sum / 100).toFixed(2) : "";
    }
    box.placeholder = names.length
      ? "Add another…"
      : options.length
        ? "Type a service, like oil"
        : "Type your first service, then Enter";
  }

  function add(name) {
    if (!isPicked(name)) {
      const chip = document.createElement("span");
      chip.className = "chip";
      const field = document.createElement("input");
      field.type = "hidden";
      field.name = "service";
      field.value = name;
      const remove = document.createElement("button");
      remove.type = "button";
      remove.setAttribute("aria-label", "Remove " + name);
      remove.textContent = "×";
      chip.append(field, name, remove);
      picked.insertBefore(chip, box);
    }
    box.value = "";
    fill();
  }

  function drop(chip) {
    chip.remove();
    fill();
    box.focus();
  }

  // match finds the service he means by what he typed: the one with that
  // name, removed or not, else the first one on the list whose name holds
  // it. With no match, what he typed is a new service.
  function match(typed) {
    const free = options.filter((o) => !isPicked(o.value));
    const found =
      free.find((o) => same(o.value, typed)) ||
      removed.find((o) => same(o.value, typed)) ||
      free.find((o) => o.value.toLowerCase().includes(typed.toLowerCase()));
    if (found) return found.value;
    return typed[0].toUpperCase() + typed.slice(1);
  }

  box.addEventListener("keydown", (e) => {
    const typed = box.value.trim().replace(/\s+/g, " ");
    if (e.key === "Enter" && typed) {
      // With the box empty, Enter saves the job as in any other field.
      e.preventDefault();
      add(match(typed));
    } else if (e.key === "Backspace" && !box.value) {
      const chips = picked.querySelectorAll(".chip");
      if (chips.length) {
        e.preventDefault();
        drop(chips[chips.length - 1]);
      }
    }
  });

  // Picking a name from the browser's suggestions adds it at once. Typing a
  // whole name does not, since he may be typing a longer one.
  box.addEventListener("input", (e) => {
    if (e.inputType && e.inputType !== "insertReplacementText") return;
    const o = onList(box.value.trim());
    if (o) add(o.value);
  });

  picked.addEventListener("click", (e) => {
    const button = e.target.closest(".chip button");
    if (button) drop(button.closest(".chip"));
  });

  for (const field of amounts) {
    form.elements[field].addEventListener("input", () => {
      form.elements[field + "_typed"].value = "1";
    });
  }

  // The vehicle picker on "All jobs". Picking a vehicle moves on to the
  // services. "+ New vehicle…" opens the new vehicle form, which comes back
  // here with the new vehicle picked. What he typed so far waits in the
  // browser's session storage and fills the form in again when he is back,
  // whether he saved the vehicle or not.
  const vehicle = document.getElementById("vehicle");
  if (!vehicle) return;
  const draftKey = "garage-job-draft";
  const fields = ["date", "odometer", "spent", "charged", "note", "spent_typed", "charged_typed"];
  vehicle.addEventListener("change", () => {
    if (vehicle.value === "new") {
      const draft = { services: pickedNames() };
      for (const name of fields) draft[name] = form.elements[name].value;
      try {
        sessionStorage.setItem(draftKey, JSON.stringify(draft));
      } catch {
        // Without storage the form starts empty again, as before.
      }
      // Going back to this page then shows no vehicle picked.
      vehicle.value = "";
      location.href = "/vehicles/new?for=all-jobs";
    } else if (vehicle.value) {
      box.focus();
    }
  });
  // An edit form is about a saved job, so the draft waits for the next new
  // one.
  if (form.classList.contains("edit")) return;
  let draft = null;
  try {
    draft = JSON.parse(sessionStorage.getItem(draftKey));
    sessionStorage.removeItem(draftKey);
  } catch {
    draft = null;
  }
  // A form the server sent back with a message already holds what he typed.
  // The hidden message is the one for files the browser leaves out.
  if (draft && !form.querySelector(".msg:not([hidden])")) {
    for (const name of draft.services || []) add(name);
    for (const name of fields) {
      if (typeof draft[name] === "string") form.elements[name].value = draft[name];
    }
  }
})();
