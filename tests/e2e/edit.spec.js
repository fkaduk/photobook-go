const { test, expect } = require("@playwright/test");

test("crops a photo before assigning and can reset it afterward", async ({
  page,
  request,
}) => {
  const created = await request.post("/projects", {
    form: { name: "Edit Book", format_id: "1" },
    maxRedirects: 0,
  });
  const projectPath = created.headers().location;
  await page.goto(`${projectPath}/import`);
  await expect(page.getByRole("button", { name: "Edit →" })).toBeDisabled();
  await page.getByRole("button", { name: "Use demo photos" }).click();
  await page.getByRole("link", { name: "Edit →" }).click();
  await expect(page.locator('.workflow [aria-current="step"]')).toHaveText(
    /Edit/,
  );
  const guides = page
    .getByRole("region", { name: "Crop guides" })
    .locator("canvas");
  const cropped = page
    .getByRole("region", { name: "Cropped preview" })
    .locator("canvas");
  await expect(guides).toBeVisible();
  await expect(cropped).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Reset crop", exact: true }),
  ).toHaveCount(0);
  expect((await guides.boundingBox()).y).toBeLessThan(
    (await cropped.boundingBox()).y,
  );
  await expect(
    page.getByRole("heading", { name: "Beach-01.png" }),
  ).toBeVisible();
  await page.getByLabel("Rotate").selectOption("1");
  await expect(page.getByLabel("Brightness")).toHaveCount(0);
  await page.getByLabel("Crop preset").selectOption("1");
  const applyCrop = page.getByRole("button", { name: "Apply centered crop" });
  await applyCrop.click();
  await expect(guides).toHaveJSProperty("height", 240);
  await expect(cropped).toHaveJSProperty("width", 180);
  await expect(cropped).toHaveJSProperty("height", 180);
  await guides.dblclick();
  await expect(cropped).toHaveJSProperty("height", 240);
  await expect(page.getByLabel("Rotate")).toHaveValue("1");
  await applyCrop.click();
  await page.getByRole("button", { name: "Save edit" }).click();
  await expect(page.locator(".edit-controls")).toContainText("180 × 180 px");

  await page.getByRole("button", { name: "Assign →", exact: true }).click();
  const photoPage = page
    .locator(".book-page")
    .filter({ has: page.getByAltText("Beach-01.png", { exact: true }) });
  await expect(photoPage).toHaveCount(1);
  const pageID = await photoPage.getAttribute("data-page-id");
  await page.getByRole("link", { name: "Layout →", exact: true }).click();
  await expect(page.getByText(/below 300 ppi/)).toBeVisible();
  const editStep = page
    .getByRole("navigation", { name: "Book creation progress" })
    .getByRole("link", { name: /Edit/ });
  await expect(editStep).toHaveText("✓Edit");
  await editStep.click();
  await page.getByRole("button", { name: "Reset to original" }).click();
  await expect(page.locator(".edit-controls")).toContainText("240 × 180 px");
  await page.getByRole("button", { name: "Assign →", exact: true }).click();
  await expect(photoPage).toHaveAttribute("data-page-id", pageID);
});
