(() => {
  const form = document.querySelector("#photo-edit-form");
  const original = document.querySelector("#edit-original");
  const canvas = document.querySelector("#edit-canvas");
  const context = canvas.getContext("2d");
  const result = document.querySelector("#edit-result");
  const resultContext = result.getContext("2d");
  if (!context || !resultContext) return;

  const rotation = form.elements.rotation;
  const pixels = document.createElement("canvas");
  const pixelContext = pixels.getContext("2d");
  if (!pixelContext) return;
  const scale = 10_000;
  let previousRotation = Number(rotation.value);
  let drawnRotation;
  let drag;
  let dirty = false;

  function crop() {
    const left = Math.min(scale - 1, Math.max(0, +form.elements.crop_x.value));
    const top = Math.min(scale - 1, Math.max(0, +form.elements.crop_y.value));
    return {
      left,
      top,
      width: Math.min(scale - left, Math.max(1, +form.elements.crop_w.value)),
      height: Math.min(scale - top, Math.max(1, +form.elements.crop_h.value)),
    };
  }

  function setCrop(left, top, width, height) {
    form.elements.crop_x.value = left;
    form.elements.crop_y.value = top;
    form.elements.crop_w.value = width;
    form.elements.crop_h.value = height;
    dirty = true;
  }

  // Cache rotated pixels so dragging a crop only redraws the guides and result.
  function updatePixels() {
    const turns = Number(rotation.value);
    if (turns === drawnRotation) return;
    drawnRotation = turns;
    pixels.width = turns % 2 ? original.naturalHeight : original.naturalWidth;
    pixels.height = turns % 2 ? original.naturalWidth : original.naturalHeight;
    pixelContext.save();
    if (turns === 1) pixelContext.translate(pixels.width, 0);
    if (turns === 2) pixelContext.translate(pixels.width, pixels.height);
    if (turns === 3) pixelContext.translate(0, pixels.height);
    pixelContext.rotate((turns * Math.PI) / 2);
    pixelContext.drawImage(original, 0, 0);
    pixelContext.restore();
  }

  function draw() {
    if (!original.naturalWidth) return;
    updatePixels();
    const { left, top, width, height } = crop();
    const x = Math.min(
      pixels.width - 1,
      Math.round((pixels.width * left) / scale),
    );
    const y = Math.min(
      pixels.height - 1,
      Math.round((pixels.height * top) / scale),
    );
    const w = Math.max(
      1,
      Math.round((pixels.width * (left + width)) / scale) - x,
    );
    const h = Math.max(
      1,
      Math.round((pixels.height * (top + height)) / scale) - y,
    );
    result.width = w;
    result.height = h;
    resultContext.drawImage(pixels, x, y, w, h, 0, 0, w, h);

    canvas.width = pixels.width;
    canvas.height = pixels.height;
    context.drawImage(pixels, 0, 0);
    context.fillStyle = "rgba(0, 0, 0, 0.6)";
    context.beginPath();
    context.rect(0, 0, canvas.width, canvas.height);
    context.rect(x, y, w, h);
    context.fill("evenodd");
    context.strokeStyle = "#fff";
    context.strokeRect(x + 0.5, y + 0.5, w - 1, h - 1);
  }

  function cropPoint(event) {
    const bounds = canvas.getBoundingClientRect();
    const unit = (value) =>
      Math.min(scale, Math.max(0, Math.round(value * scale)));
    return {
      x: unit((event.clientX - bounds.left) / bounds.width),
      y: unit((event.clientY - bounds.top) / bounds.height),
    };
  }

  function dragCrop(event) {
    const end = cropPoint(event);
    const width = Math.abs(end.x - drag.start.x);
    const height = Math.abs(end.y - drag.start.y);
    if (width < 10 || height < 10) return;
    setCrop(
      Math.min(drag.start.x, end.x),
      Math.min(drag.start.y, end.y),
      width,
      height,
    );
    draw();
  }

  canvas.addEventListener("pointerdown", (event) => {
    if (drag || event.button !== 0) return;
    drag = { id: event.pointerId, start: cropPoint(event) };
    canvas.setPointerCapture(event.pointerId);
  });
  canvas.addEventListener("pointermove", (event) => {
    if (drag?.id === event.pointerId) dragCrop(event);
  });
  canvas.addEventListener("pointerup", (event) => {
    if (drag?.id === event.pointerId) dragCrop(event);
  });
  canvas.addEventListener("lostpointercapture", () => {
    drag = undefined;
  });

  canvas.addEventListener("dblclick", () => {
    setCrop(0, 0, scale, scale);
    draw();
  });
  document.querySelector("#edit-center-crop").addEventListener("click", () => {
    const ratio = Number(document.querySelector("#edit-crop-ratio").value);
    const width = Number(original.dataset.width);
    const height = Number(original.dataset.height);
    const originalRatio =
      Number(rotation.value) % 2 ? height / width : width / height;
    const cropW = Math.round(scale * Math.min(1, ratio / originalRatio));
    const cropH = Math.round(scale * Math.min(1, originalRatio / ratio));
    setCrop(
      Math.floor((scale - cropW) / 2),
      Math.floor((scale - cropH) / 2),
      cropW,
      cropH,
    );
    draw();
  });

  form.addEventListener("input", (event) => {
    dirty = true;
    if (event.target === rotation) {
      let { left, top, width, height } = crop();
      const turns = (Number(rotation.value) - previousRotation + 4) % 4;
      for (let i = 0; i < turns; i += 1) {
        [left, top, width, height] = [
          scale - top - height,
          left,
          height,
          width,
        ];
      }
      setCrop(left, top, width, height);
      previousRotation = Number(rotation.value);
    }
    draw();
  });
  form.addEventListener("submit", () => {
    dirty = false;
  });
  window.addEventListener("beforeunload", (event) => {
    if (dirty) event.preventDefault();
  });

  function startPreview() {
    if (!original.naturalWidth) return;
    original.hidden = true;
    canvas.hidden = false;
    result.hidden = false;
    document.querySelector("#edit-drag-help").hidden = false;
    document.querySelector("#edit-crop-presets").hidden = false;
    draw();
  }

  original.addEventListener("load", startPreview, { once: true });
  if (original.complete) startPreview();
})();
