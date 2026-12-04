// The search box above the vehicle list. It runs over the rows already on
// the page: a vehicle stays when its name, customer or plate holds what was
// typed, and a customer with no vehicle left is hidden.
(function () {
  const box = document.getElementById("find");
  const none = document.getElementById("find-none");
  if (!box || !none) return;

  function filter() {
    const query = box.value.trim().toLowerCase();
    let shown = 0;
    for (const customer of document.querySelectorAll(".slist .cust")) {
      let left = 0;
      for (const row of customer.querySelectorAll("[data-find]")) {
        const match = row.dataset.find.toLowerCase().includes(query);
        row.hidden = !match;
        if (match) left++;
      }
      customer.hidden = left === 0;
      shown += left;
    }
    none.hidden = shown > 0 || query === "";
  }

  box.addEventListener("input", filter);
  // The browser may put back what was typed when the mechanic goes back to
  // this page.
  filter();
})();
