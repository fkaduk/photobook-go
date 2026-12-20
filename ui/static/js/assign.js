(() => {
  const photoDataType = "application/x-photobook-photo";
  document.addEventListener("dragstart", (event) => {
    const photo = event.target.closest(".assign-photo");
    if (!photo) return;
    event.dataTransfer.setData(photoDataType, photo.dataset.photoId);
    event.dataTransfer.effectAllowed = "move";
  });
  document.addEventListener("dragover", (event) => {
    const dropTarget = event.target.closest("[data-page-id], #unassigned-tray");
    if (!dropTarget || !event.dataTransfer.types.includes(photoDataType))
      return;
    event.preventDefault();
    event.dataTransfer.dropEffect = "move";
    dropTarget.classList.add("drop-hover");
  });
  document.addEventListener("dragleave", (event) => {
    const dropTarget = event.target.closest("[data-page-id], #unassigned-tray");
    if (dropTarget && !dropTarget.contains(event.relatedTarget))
      dropTarget.classList.remove("drop-hover");
  });
  document.addEventListener("dragend", () => {
    document
      .querySelectorAll(".drop-hover")
      .forEach((target) => target.classList.remove("drop-hover"));
  });
  document.addEventListener("drop", (event) => {
    const dropTarget = event.target.closest("[data-page-id], #unassigned-tray");
    if (!dropTarget || !event.dataTransfer.types.includes(photoDataType))
      return;
    event.preventDefault();
    dropTarget.classList.remove("drop-hover");
    const photoID = Number(event.dataTransfer.getData(photoDataType));
    if (!Number.isSafeInteger(photoID) || photoID < 1) return;
    const projectID =
      document.querySelector("#assignment-board").dataset.projectId;
    const pageID = dropTarget.dataset.pageId;
    const action = pageID ? "place" : "unassign";
    htmx.ajax(
      "POST",
      `/projects/${projectID}/assign/photos/${photoID}/${action}`,
      {
        target: "#assignment-board",
        swap: "outerHTML",
        values: pageID ? { page_id: pageID } : {},
      },
    );
  });
  document.body.addEventListener("htmx:afterRequest", (event) => {
    if (!event.detail.requestConfig.path.includes("/assign/")) return;
    const assignmentError = document.querySelector("#assignment-error");
    assignmentError.hidden = event.detail.successful;
    if (!event.detail.successful)
      assignmentError.textContent =
        "The assignment could not be saved. Please try again.";
  });
})();
