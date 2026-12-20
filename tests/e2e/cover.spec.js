const { test, expect } = require("@playwright/test");
const { PDFDocument } = require("pdf-lib");

async function setRange(locator, value) {
  await locator.evaluate((input, nextValue) => {
    input.value = nextValue;
    input.dispatchEvent(new Event("input", { bubbles: true }));
  }, value);
}

test("reserves a cover photo and exports a wraparound cover", async ({
  page,
  request,
}) => {
  let projectPath;

  await test.step("Reserve one imported photo for the cover", async () => {
    const created = await request.post("/projects", {
      form: { name: "Cover Book", format_id: "1" },
      maxRedirects: 0,
    });
    projectPath = created.headers().location;
    await page.goto(`${projectPath}/import`);
    await page.getByRole("button", { name: "Use demo photos" }).click();
    await expect(
      page.locator(".photo-row").first().locator(".photo-cover button"),
    ).toBeDisabled();
    const coverPhoto = page.locator(".photo-row").nth(2);
    await coverPhoto
      .getByRole("button", { name: /Use .* for the cover/ })
      .click();
    await expect(coverPhoto.locator(".photo-cover button")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(coverPhoto.locator(".photo-inclusion button")).toBeDisabled();
  });

  await test.step("Finish the interior and open Cover", async () => {
    await page.getByRole("button", { name: "Assign →", exact: true }).click();
    await page.getByRole("link", { name: "Layout →", exact: true }).click();
    await page.getByRole("link", { name: "Cover →", exact: true }).click();
    await expect(page.locator('.workflow [aria-current="step"]')).toContainText(
      "Cover",
    );
    await expect(page.locator("#cover-export")).toHaveAttribute(
      "aria-disabled",
      "true",
    );
  });

  await test.step("Autosave settings and refresh the guided preview", async () => {
    await expect(page.locator("#reveal-controls")).toBeHidden();
    await page.getByLabel("Cover style").selectOption("photo-reveal");
    await expect(page.locator("#reveal-controls")).toBeVisible();
    await page.getByLabel("Cover title").fill("Our Summer");
    await page.getByLabel("Title font").selectOption("go-mono");
    await page.getByLabel("Spine width (mm)").fill("12");
    await setRange(page.getByLabel("Title position"), "58");
    await setRange(page.getByLabel("Title size"), "72");
    await setRange(page.getByLabel("Fade start"), "35");
    await setRange(page.getByLabel("Fade softness"), "25");
    await expect(page.locator("#title-y-value")).toHaveText("58%");
    await expect(page.locator("#title-size-value")).toHaveText("72 pt");
    await expect(page.locator("#fade-start-value")).toHaveText("35%");
    await expect(page.locator("#fade-length-value")).toHaveText("25%");
    await expect(page.locator("#cover-save-status")).toHaveText("Saved");
    await expect(page.locator("#cover-preview")).toBeVisible();
    await expect
      .poll(() =>
        page
          .locator("#cover-preview")
          .evaluate((image) => image.complete && image.naturalWidth > 0),
      )
      .toBe(true);
    await page.screenshot({
      path: "build/cover-photo-reveal.png",
      fullPage: true,
    });
    await page.reload();
    await expect(page.getByLabel("Cover style")).toHaveValue("photo-reveal");
    await expect(page.getByLabel("Cover title")).toHaveValue("Our Summer");
    await expect(page.getByLabel("Title font")).toHaveValue("go-mono");
    await expect(page.getByLabel("Spine width (mm)")).toHaveValue("12");
    await expect(page.getByLabel("Title position")).toHaveValue("58");
    await expect(page.getByLabel("Title size")).toHaveValue("72");
    await expect(page.getByLabel("Fade start")).toHaveValue("35");
    await expect(page.getByLabel("Fade softness")).toHaveValue("25");
    await page.getByLabel("Cover style").selectOption("default");
    await expect(page.locator("#reveal-controls")).toBeHidden();
    await page.getByLabel("Cover style").selectOption("photo-reveal");
    await expect(page.locator("#reveal-controls")).toBeVisible();
    await expect(page.locator("#cover-save-status")).toHaveText("Saved");
  });

  await test.step("Download the separate print-sized cover PDF", async () => {
    await page.getByLabel("Cover title").fill("Our Summer Updated");
    const downloadPromise = page.waitForEvent("download");
    await page.getByRole("link", { name: "Export cover" }).click();
    const download = await downloadPromise;
    expect(download.suggestedFilename()).toBe("Cover Book-cover.pdf");
    const chunks = [];
    for await (const chunk of await download.createReadStream())
      chunks.push(chunk);
    const pdf = await PDFDocument.load(Buffer.concat(chunks), {
      updateMetadata: false,
    });
    expect(pdf.getPageCount()).toBe(1);
    const { width, height } = pdf.getPage(0).getSize();
    expect(width).toBeCloseTo((438 / 25.4) * 72, 1);
    expect(height).toBeCloseTo((216 / 25.4) * 72, 1);
  });
});
