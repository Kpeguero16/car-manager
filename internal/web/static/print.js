// "Print / Save PDF" on a printout opens the browser's print dialog, where
// the mechanic prints the sheet or saves it as a PDF. print.css decides what
// the dialog shows.
(function () {
  const button = document.getElementById("print");
  if (!button) return;
  button.addEventListener("click", () => window.print());
})();
