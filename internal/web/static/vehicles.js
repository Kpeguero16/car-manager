// The search box and the "show archived" switch on the vehicle list. They
// run over the rows already on the page: a vehicle stays when its name,
// customer or plate holds what was typed, and an archived one only while the
// switch is on. A customer with no vehicle left is hidden.
(function () {
  const box = document.getElementById("find");
  const none = document.getElementById("find-none");
  if (!box || !none) return;
  const archivedSwitch = document.getElementById("show-archived");

  function filter() {
    const query = box.value.trim().toLowerCase();
    const showArchived = archivedSwitch !== null && archivedSwitch.checked;
    let shown = 0;
    for (const customer of document.querySelectorAll(".slist .cust")) {
      let left = 0;
      for (const row of customer.querySelectorAll("[data-find]")) {
        const match = row.dataset.find.toLowerCase().includes(query) &&
          (showArchived || !row.hasAttribute("data-archived"));
        row.hidden = !match;
        if (match) left++;
      }
      customer.hidden = left === 0;
      shown += left;
    }
    none.hidden = shown > 0 || query === "";
  }

  box.addEventListener("input", filter);
  if (archivedSwitch) archivedSwitch.addEventListener("change", filter);
  // The browser may put back what was typed, and the switch, when the
  // mechanic goes back to this page.
  filter();
})();
