// "Print / Save PDF" on a printout opens the browser's print dialog, where
// the mechanic prints the sheet or saves it as a PDF. print.css decides what
// the dialog shows.
//
// On the Export tab, picking another vehicle opens its printout at once,
// with the printout that is on, so the sheet always shows the vehicle the
// picker names.
(function () {
  const button = document.getElementById("print");
  if (button) button.addEventListener("click", () => window.print());

  const exportBar = document.querySelector('form.rbar[action="/export"]');
  if (exportBar) {
    exportBar.addEventListener("change", () => {
      exportBar.requestSubmit(exportBar.querySelector('[aria-pressed="true"]'));
    });
  }
})();
