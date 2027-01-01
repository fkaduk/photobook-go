(() => {
  "use strict";

  const addButton = document.querySelector("#format-add");
  const formatDialog = document.querySelector("#format-dialog");
  const formatForm = document.querySelector("#format-form");
  const formatError = document.querySelector("#format-error");
  const formatSelect = document.querySelector("#book-format");
  const preview = document.querySelector("#setup-preview");
  const presetButton = document.querySelector("#preset-open");
  const presetDialog = document.querySelector("#preset-dialog");
  const presetForm = document.querySelector("#preset-form");
  const providerSelect = document.querySelector("#preset-provider");
  const presetFields = document.querySelector("#preset-fields");
  const presetApply = document.querySelector("#preset-apply");
  const presetError = document.querySelector("#preset-error");
  const barcodeEnabled = document.querySelector("#barcode-enabled");
  const barcodeFields = document.querySelector("#barcode-fields");
  if (!addButton || !formatDialog || !formatForm) return;

  let providerData;
  let providerValues = {};
  let presetProvenance;

  const defaultParameters = () => ({
    version: 1,
    required_page_count: 0,
    content: {
      width_mm: 210,
      height_mm: 210,
      bleed: { top_mm: 0, bottom_mm: 0, inside_mm: 0, outside_mm: 0 },
      safe: { top_mm: 10, bottom_mm: 10, inside_mm: 10, outside_mm: 10 },
    },
    cover: {
      panel_width_mm: 210,
      panel_height_mm: 210,
      bleed: { top_mm: 3, bottom_mm: 3, inside_mm: 3, outside_mm: 3 },
      safe: { top_mm: 10, bottom_mm: 10, inside_mm: 10, outside_mm: 10 },
      spine: { width_mm: 0, text_width_mm: 0, max_text_height_mm: 2.469444 },
      hinge_width_mm: 0,
    },
  });

  const valueAt = (object, path) =>
    path.split(".").reduce((value, part) => value?.[part], object);

  const setValueAt = (object, path, value) => {
    const parts = path.split(".");
    const property = parts.pop();
    const parent = parts.reduce((value, part) => {
      value[part] ??= {};
      return value[part];
    }, object);
    parent[property] = value;
  };

  const fillParameterForm = (parameters) => {
    for (const input of formatForm.querySelectorAll("[data-parameter]")) {
      const value = valueAt(parameters, input.dataset.parameter);
      input.value = value ?? 0;
    }
    barcodeEnabled.checked = Boolean(parameters.cover.barcode);
    barcodeFields.hidden = !barcodeEnabled.checked;
  };

  const readParameterForm = () => {
    const parameters = defaultParameters();
    for (const input of formatForm.querySelectorAll("[data-parameter]")) {
      if (input.closest("#barcode-fields") && !barcodeEnabled.checked) continue;
      setValueAt(parameters, input.dataset.parameter, Number(input.value || 0));
    }
    if (!barcodeEnabled.checked) delete parameters.cover.barcode;
    return parameters;
  };

  const showError = (element, message) => {
    element.textContent = message;
    element.hidden = !message;
  };

  addButton.addEventListener("click", () => {
    formatForm.reset();
    fillParameterForm(defaultParameters());
    presetProvenance = undefined;
    showError(formatError, "");
    formatDialog.showModal();
    document.querySelector("#format-name").focus();
  });

  for (const button of document.querySelectorAll("[data-close-dialog]")) {
    button.addEventListener("click", () => {
      document.querySelector(`#${button.dataset.closeDialog}`).close();
    });
  }

  barcodeEnabled.addEventListener("change", () => {
    barcodeFields.hidden = !barcodeEnabled.checked;
  });

  presetButton.addEventListener("click", () => {
    presetForm.reset();
    providerData = undefined;
    providerValues = {};
    presetFields.replaceChildren();
    presetApply.disabled = true;
    showError(presetError, "");
    presetDialog.showModal();
    providerSelect.focus();
  });

  providerSelect.addEventListener("change", async () => {
    providerData = undefined;
    providerValues = {};
    presetFields.replaceChildren();
    presetApply.disabled = true;
    showError(presetError, "");
    if (!providerSelect.value) return;
    try {
      const response = await fetch(
        `/format-presets/${encodeURIComponent(providerSelect.value)}`,
      );
      const result = await response.json();
      if (!response.ok)
        throw new Error(result.error || "Unable to load presets.");
      providerData = result;
      renderProviderFields();
    } catch (error) {
      showError(presetError, error.message);
    }
  });

  const renderProviderFields = () => {
    const fragment = document.createDocumentFragment();
    providerData.fields.forEach((field, index) => {
      const compatible = providerData.combinations.filter((combination) =>
        providerData.fields
          .slice(0, index)
          .every(
            (previous) =>
              !providerValues[previous.name] ||
              combination.values[previous.name] ===
                providerValues[previous.name],
          ),
      );
      const options = new Map();
      for (const combination of compatible) {
        options.set(
          combination.values[field.name],
          combination.labels[field.name],
        );
      }
      if (!options.has(providerValues[field.name]))
        providerValues[field.name] = "";

      const wrapper = document.createElement("div");
      wrapper.className = "field";
      const label = document.createElement("label");
      label.htmlFor = `preset-${field.name}`;
      label.textContent = field.label;
      const select = document.createElement("select");
      select.id = label.htmlFor;
      select.required = true;
      select.append(new Option(`Choose ${field.label.toLowerCase()}`, ""));
      for (const [value, text] of options)
        select.append(new Option(text, value));
      select.value = providerValues[field.name];
      select.addEventListener("change", () => {
        providerValues[field.name] = select.value;
        for (const later of providerData.fields.slice(index + 1))
          delete providerValues[later.name];
        renderProviderFields();
      });
      wrapper.append(label, select);
      fragment.append(wrapper);
    });
    presetFields.replaceChildren(fragment);
    presetApply.disabled = !providerData.fields.every(
      (field) => providerValues[field.name],
    );
  };

  presetForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (!providerData || presetApply.disabled) return;
    presetApply.disabled = true;
    showError(presetError, "");
    try {
      const response = await fetch(
        `/format-presets/${encodeURIComponent(providerData.id)}/resolve`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ values: providerValues }),
        },
      );
      const result = await response.json();
      if (!response.ok)
        throw new Error(result.error || "Unable to calculate this preset.");
      fillParameterForm(result.parameters);
      presetProvenance = {
        provider: providerData.id,
        values: { ...providerValues },
      };
      const selectedLabels = providerData.fields.map((field) => {
        const match = providerData.combinations.find(
          (combination) =>
            combination.values[field.name] === providerValues[field.name],
        );
        return match?.labels[field.name] || providerValues[field.name];
      });
      if (!document.querySelector("#format-name").value) {
        document.querySelector("#format-name").value =
          `${providerData.name} · ${selectedLabels.join(" · ")}`;
      }
      presetDialog.close();
    } catch (error) {
      showError(presetError, error.message);
      presetApply.disabled = false;
    }
  });

  formatForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    const submit = formatForm.querySelector('[type="submit"]');
    submit.disabled = true;
    showError(formatError, "");
    const request = {
      name: document.querySelector("#format-name").value,
      parameters: readParameterForm(),
      preset_provider: presetProvenance?.provider || "",
      preset_selection: presetProvenance?.values || null,
    };
    try {
      const response = await fetch("/formats", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(request),
      });
      const result = await response.json();
      if (!response.ok)
        throw new Error(result.error || "Unable to add this format.");
      const option = new Option(result.Name, result.ID, true, true);
      formatSelect.append(option);
      formatSelect.dispatchEvent(new Event("change"));
      formatDialog.close();
    } catch (error) {
      showError(formatError, error.message);
    } finally {
      submit.disabled = false;
    }
  });

  formatSelect.addEventListener("change", () => {
    preview.src = `/setup/preview.svg?format_id=${encodeURIComponent(formatSelect.value)}`;
  });
})();
