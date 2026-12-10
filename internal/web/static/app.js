// Show that the advisor is working while its form is being submitted. The
// page works the same without this script; it only adds the waiting state.
for (const form of document.querySelectorAll("form.ask")) {
  form.addEventListener("submit", () => {
    form.setAttribute("aria-busy", "true");
    const note = form.querySelector(".waiting-note");
    if (note) note.hidden = false;
    // Disable after the browser has collected the form data.
    setTimeout(() => {
      for (const button of form.querySelectorAll("button")) button.disabled = true;
    }, 0);
  });
}
