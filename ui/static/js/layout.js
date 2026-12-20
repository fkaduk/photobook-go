(() => {
  // Capture image failures because native error events do not bubble.
  document.addEventListener(
    "error",
    (event) => {
      if (
        !(event.target instanceof HTMLImageElement) ||
        !event.target.closest("#layout-workspace")
      )
        return;
      const errorMessage = document.querySelector("#layout-error");
      errorMessage.hidden = false;
      errorMessage.textContent =
        "A Typst preview could not be rendered. Reload to retry.";
    },
    true,
  );
  document.addEventListener("htmx:afterRequest", (event) => {
    if (!event.detail.requestConfig.path.includes("/layout/")) return;
    const errorMessage = document.querySelector("#layout-error");
    errorMessage.hidden = event.detail.successful;
    if (!event.detail.successful)
      errorMessage.textContent =
        event.detail.xhr.status === 409
          ? "This page changed. Reload to review its new layout options."
          : "The layout could not be saved. Please try again.";
  });
})();
