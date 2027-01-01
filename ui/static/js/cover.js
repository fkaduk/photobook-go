(() => {
  const form = document.querySelector("#cover-form");
  if (!form) return;
  form.classList.add("cover-form-enhanced");

  const projectID = form.action.match(/\/projects\/(\d+)\/cover$/)?.[1];
  const preview = document.querySelector("#cover-preview");
  const prompt = document.querySelector("#cover-preview-prompt");
  const previewError = document.querySelector("#cover-preview-error");
  const saveStatus = document.querySelector("#cover-save-status");
  const saveError = document.querySelector("#cover-save-error");
  const spineWidth = document.querySelector("#spine-width");
  const spineTitleNote = document.querySelector("#spine-title-note");
  const title = document.querySelector("#cover-title");
  const style = document.querySelector("#cover-style");
  const revealControls = document.querySelector("#reveal-controls");
  const titleY = document.querySelector("#title-y");
  const titleYValue = document.querySelector("#title-y-value");
  const titleSize = document.querySelector("#title-size");
  const titleSizeValue = document.querySelector("#title-size-value");
  const fadeStart = document.querySelector("#fade-start");
  const fadeStartValue = document.querySelector("#fade-start-value");
  const fadeLength = document.querySelector("#fade-length");
  const fadeLengthValue = document.querySelector("#fade-length-value");
  const fadeLengthLimit = Number(fadeLength.max);
  const requirement = document.querySelector("#cover-requirement");
  const exportControl = document.querySelector("#cover-export");
  const hasPhoto = form.dataset.hasPhoto === "true";
  const photoEligible = form.dataset.photoEligible === "true";
  let saveTimer;
  let saveQueue = Promise.resolve();
  let editRevision = 0;
  let dirty = false;

  function coverIssue() {
    if (style.value === "photo-reveal" && !hasPhoto)
      return "Photo Reveal requires a cover photo. Choose one in Import.";
    if (hasPhoto && !photoEligible)
      return "Choose a cover photo whose aspect ratio is within 15% of the book.";
    if (style.value === "photo-reveal" && !title.value.trim())
      return "Photo Reveal requires a title.";
    if (form.dataset.pageCountIssue) return form.dataset.pageCountIssue;
    if (!spineWidth.value)
      return "Enter the printer's spine width to generate the wraparound preview.";
    return "";
  }

  function syncRevealControls() {
    revealControls.hidden = style.value !== "photo-reveal";
    titleYValue.textContent = `${titleY.value}%`;
    titleSizeValue.textContent = `${titleSize.value} pt`;
    fadeStartValue.textContent = `${fadeStart.value}%`;
    const availableLength = Math.max(
      Number(fadeLength.min),
      Math.min(fadeLengthLimit, 100 - Number(fadeStart.value)),
    );
    fadeLength.max = availableLength;
    if (Number(fadeLength.value) > availableLength)
      fadeLength.value = availableLength;
    fadeLengthValue.textContent = `${fadeLength.value}%`;
  }

  function save() {
    if (!form.reportValidity()) return Promise.resolve(false);
    const savingRevision = editRevision;
    const formData = new FormData(form);
    saveQueue = saveQueue.then(async () => {
      if (savingRevision === editRevision) {
        saveStatus.textContent = "Saving…";
        saveError.hidden = true;
      }
      try {
        const response = await fetch(form.action, {
          method: "POST",
          body: formData,
          headers: { Accept: "application/json" },
        });
        if (!response.ok) throw new Error(await response.text());
        if (savingRevision !== editRevision) return false;
        dirty = false;
        saveStatus.textContent = "Saved";
        const spineTitleSize = Number(form.dataset.spineTitleSize);
        const availablePoints =
          ((Number(form.dataset.panelHeight) -
            Number(form.dataset.safeVertical)) *
            72) /
          25.4;
        spineTitleNote.hidden =
          !spineWidth.value ||
          !title.value.trim() ||
          (Number(spineWidth.value) >= 5 &&
            [...title.value.trim()].length * spineTitleSize * 0.75 <=
              availablePoints);
        const issue = coverIssue();
        requirement.textContent = issue;
        requirement.hidden = !issue;
        if (issue) {
          exportControl.removeAttribute("href");
          exportControl.setAttribute("aria-disabled", "true");
          exportControl.classList.add("disabled-action");
          exportControl.title = issue;
          preview.hidden = true;
          prompt.textContent = issue;
          prompt.hidden = false;
          previewError.hidden = true;
          return true;
        }
        exportControl.href = `/projects/${projectID}/cover.pdf`;
        exportControl.removeAttribute("aria-disabled");
        exportControl.classList.remove("disabled-action");
        exportControl.removeAttribute("title");
        prompt.hidden = true;
        previewError.hidden = true;
        preview.hidden = false;
        preview.src = `/projects/${projectID}/cover/preview.svg?saved=${Date.now()}`;
        return true;
      } catch (error) {
        if (savingRevision !== editRevision) return false;
        saveStatus.textContent = "Not saved";
        saveError.textContent =
          error.message.trim() || "Could not save the cover.";
        saveError.hidden = false;
        return false;
      }
    });
    return saveQueue;
  }

  syncRevealControls();
  style.addEventListener("change", syncRevealControls);
  form.addEventListener("input", () => {
    syncRevealControls();
    editRevision += 1;
    dirty = true;
    clearTimeout(saveTimer);
    saveStatus.textContent = "Unsaved changes";
    saveTimer = setTimeout(save, 350);
  });
  form.addEventListener("submit", (event) => {
    if (window.fetch) {
      event.preventDefault();
      clearTimeout(saveTimer);
      save();
    }
  });
  document.addEventListener("click", async (event) => {
    const link = event.target.closest("a[href]");
    if (!dirty || !link || event.defaultPrevented || event.button !== 0) return;
    event.preventDefault();
    clearTimeout(saveTimer);
    if (await save()) window.location.assign(link.href);
  });
  window.addEventListener("beforeunload", (event) => {
    if (dirty) event.preventDefault();
  });
  preview.addEventListener("error", () => {
    preview.hidden = true;
    previewError.hidden = false;
  });
})();
