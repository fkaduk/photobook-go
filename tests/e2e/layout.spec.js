const { test, expect } = require("@playwright/test");
const { PDFDocument } = require("pdf-lib");

test("selects persistent generated layouts using actual Typst previews", async ({
  page,
  request,
}) => {
  let projectPath;
  let firstPageID;

  await test.step("Create and assign the layout book", async () => {
    const created = await request.post("/projects", {
      form: { name: "Layout Book", format_id: "1" },
      maxRedirects: 0,
    });
    projectPath = created.headers().location;
    await page.goto(`${projectPath}/import`);
    await page.getByRole("button", { name: "Use demo photos" }).click();
    await expect(page.locator(".photo-row")).toHaveCount(20);
    await page.getByRole("button", { name: "Assign →", exact: true }).click();
    await expect(page.locator(".book-page")).toHaveCount(5);
    firstPageID = await page
      .locator(".book-page")
      .first()
      .getAttribute("data-page-id");
  });

  await test.step("Render Typst layout previews", async () => {
    await page.getByRole("link", { name: "Layout →", exact: true }).click();
    await expect(page.locator('.workflow [aria-current="step"]')).toContainText(
      "Layout",
    );
    await expect(
      page
        .locator(".workflow .step.done")
        .filter({ hasText: "Import" })
        .locator(".step-dot"),
    ).toHaveText("✓");
    await expect(page.locator(".layout-candidate")).toHaveCount(8);
    await expect(page.locator(".page-tick")).toHaveCount(5);
    await expect(
      page.getByRole("button", { name: /Manual edit/ }),
    ).toBeDisabled();
    await expect(page.locator(".layout-spread a")).toHaveCount(1);
    // Every displayed preview comes from a Typst SVG endpoint and loads successfully.
    await expect
      .poll(() =>
        page
          .locator("#layout-workspace img")
          .evaluateAll((images) =>
            images.every((image) => image.complete && image.naturalWidth > 0),
          ),
      )
      .toBe(true);
    const stageBox = await page.locator(".layout-stage").boundingBox();
    const candidatesBox = await page.locator(".candidates").boundingBox();
    expect(candidatesBox.width).toBeLessThanOrEqual(220);
    expect(
      Math.abs(
        stageBox.y + stageBox.height - candidatesBox.y - candidatesBox.height,
      ),
    ).toBeLessThanOrEqual(1);
    await expect
      .poll(() =>
        page
          .locator(".candidates")
          .evaluate((element) => element.scrollHeight <= element.clientHeight),
      )
      .toBe(true);
    const previewURL = await page
      .locator(".layout-candidate img")
      .first()
      .getAttribute("src");
    const rendered = await request.get(previewURL);
    expect(rendered.status()).toBe(200);
    expect(await rendered.text()).toContain("data:image/png;base64,");
  });

  await test.step("Select layout 4", async () => {
    await page
      .getByRole("button", { name: "Choose layout 4", exact: true })
      .click();
    await expect(
      page.getByRole("button", { name: "Choose layout 4", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
  });

  await test.step("Persist the selection across page navigation", async () => {
    await page.reload();
    await expect(
      page.getByRole("button", { name: "Choose layout 4", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
    await page.screenshot({ path: "build/layout-desktop.png", fullPage: true });
    await page.locator(".page-tick").nth(1).click();
    await expect(page.locator(".layout-spread a")).toHaveCount(2);
    await page.locator(".page-tick").first().click();
    await expect(
      page.getByRole("button", { name: "Choose layout 4", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
  });

  await test.step("Select a layout without JavaScript", async () => {
    const nativeContext = await page
      .context()
      .browser()
      .newContext({ javaScriptEnabled: false });
    try {
      const nativePage = await nativeContext.newPage();
      await nativePage.goto(
        `${new URL(page.url()).origin}${projectPath}/layout?page=${firstPageID}`,
      );
      await nativePage
        .getByRole("button", { name: "Choose layout 2", exact: true })
        .click();
      await expect(
        nativePage.getByRole("button", {
          name: "Choose layout 2",
          exact: true,
        }),
      ).toHaveAttribute("aria-pressed", "true");
    } finally {
      await nativeContext.close();
    }
  });

  await test.step("Download the exported book in the browser", async () => {
    const downloadPromise = page.waitForEvent("download");
    await page.getByRole("link", { name: "Export book", exact: true }).click();
    const download = await downloadPromise;
    expect(await download.failure()).toBeNull();
    expect(download.suggestedFilename()).toBe("Layout Book.pdf");

    const chunks = [];
    for await (const chunk of await download.createReadStream()) {
      chunks.push(chunk);
    }
    const pdfBytes = Buffer.concat(chunks);
    expect(pdfBytes.subarray(0, 5).toString()).toBe("%PDF-");
    expect(pdfBytes.subarray(-1024).includes(Buffer.from("%%EOF"))).toBe(true);
    expect(pdfBytes.length).toBeGreaterThan(10_000);

    const pdf = await PDFDocument.load(pdfBytes, { updateMetadata: false });
    expect(pdf.isEncrypted).toBe(false);
    expect(pdf.getPageCount()).toBe(5);
    const squarePagePoints = (210 / 25.4) * 72;
    for (const exportedPage of pdf.getPages()) {
      const { width, height } = exportedPage.getSize();
      expect(width).toBeCloseTo(squarePagePoints, 1);
      expect(height).toBeCloseTo(squarePagePoints, 1);
      expect(exportedPage.getRotation().angle).toBe(0);
    }
  });

  await test.step("Invalidate only a layout whose page membership changes", async () => {
    await page
      .getByRole("navigation", { name: "Book creation progress" })
      .getByRole("link", { name: /Assign/ })
      .click();
    await expect(
      page.locator(".book-page").first().locator(".assign-photo"),
    ).toHaveCount(4);
    await page
      .getByRole("button", { name: "Split page 1", exact: true })
      .click();
    await expect(page.locator(".book-page")).toHaveCount(6);
    await page.getByRole("link", { name: "Layout →", exact: true }).click();
    await expect(
      page.getByRole("button", { name: "Choose layout 1", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator("#layout-error")).toBeHidden();
  });
});
