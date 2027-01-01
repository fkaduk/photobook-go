(() => {
  const uploadForm = document.querySelector("#upload-form");
  const photoFileInput = document.querySelector("#photo-files");
  const uploadProgress = document.querySelector("#upload-progress");
  let uploading = false;

  // Failed HTMX writes leave the persisted control intact and show a plain inline error.
  document.body.addEventListener("htmx:afterRequest", (event) => {
    // After an outerHTML swap, HTMX dispatches completion from the surviving parent.
    if (
      !event.detail.requestConfig.elt.matches(
        ".photo-star, .photo-cover, .photo-inclusion",
      )
    )
      return;
    const photoActionError = document.querySelector("#photo-action-error");
    photoActionError.hidden = event.detail.successful;
    if (!event.detail.successful) {
      photoActionError.textContent =
        "Could not save this change. Please try again.";
    }
  });

  function upload() {
    if (uploading || !photoFileInput.files.length) return;
    if (photoFileInput.files.length > 10_000) {
      photoFileInput.setCustomValidity(
        "Choose no more than 10,000 photos per batch.",
      );
      photoFileInput.reportValidity();
      return;
    }
    photoFileInput.setCustomValidity("");
    // The server enforces each file size and preserves valid files in mixed batches.
    uploading = true;
    uploadProgress.hidden = false;
    document.querySelectorAll("button").forEach((button) => {
      button.disabled = true;
    });
    // Paint the indicator before starting the multipart navigation.
    requestAnimationFrame(() => {
      requestAnimationFrame(() => uploadForm.requestSubmit());
    });
  }

  photoFileInput.addEventListener("change", upload);
})();
