// The filter on "All jobs". It runs over the rows already on the page: a job
// stays when its vehicle, customer, services or note hold what was typed. A
// month with no job left is hidden, and each month's totals and the totals
// below add up only the jobs shown.
(function () {
  const box = document.getElementById("filter");
  const table = document.getElementById("all-jobs");
  const totals = document.getElementById("all-totals");
  const none = document.getElementById("filter-none");
  if (!box || !table || !totals || !none) return;

  const cents = (text) => Math.round(parseFloat(text) * 100) || 0;
  // money shows cents as the server does: $1,234.50, with a minus sign
  // for an amount below zero, and with signed a plus sign above zero.
  function money(c, signed) {
    const sign = c < 0 ? "−" : signed && c > 0 ? "+" : "";
    c = Math.abs(c);
    const dollars = Math.floor(c / 100).toString().replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    return sign + "$" + dollars + "." + String(c % 100).padStart(2, "0");
  }
  // show writes spent, charged and profit into the place's totals.
  function show(place, spent, charged) {
    place.querySelector('[data-total="spent"]').textContent = money(spent);
    place.querySelector('[data-total="charged"]').textContent = money(charged);
    place.querySelector('[data-total="profit"]').textContent = money(charged - spent, true);
  }
  const jobs = (n) => n + (n === 1 ? " job" : " jobs");

  function filter() {
    const query = box.value.trim().toLowerCase();
    let count = 0, spent = 0, charged = 0;
    for (const month of table.tBodies) {
      const [head, ...rows] = month.rows;
      let left = 0, mSpent = 0, mCharged = 0;
      for (const row of rows) {
        const match = row.dataset.find.toLowerCase().includes(query);
        row.hidden = !match;
        if (!match) continue;
        left++;
        mSpent += cents(row.dataset.spent);
        mCharged += cents(row.dataset.charged);
      }
      month.hidden = left === 0;
      head.querySelector("[data-count]").textContent = jobs(left);
      show(head, mSpent, mCharged);
      count += left;
      spent += mSpent;
      charged += mCharged;
    }
    table.hidden = totals.hidden = count === 0;
    none.hidden = count > 0;
    totals.querySelector("[data-count]").textContent = (query ? "Filtered · " : "All jobs · ") + count;
    show(totals, spent, charged);
  }

  box.addEventListener("input", filter);
  // The browser may put back what was typed when the mechanic goes back to
  // this page.
  filter();
})();
