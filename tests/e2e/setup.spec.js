const { test, expect } = require("@playwright/test");

test("creates and renames a project from setup", async ({ page, request }) => {
  await test.step("Open the new project setup", async () => {
    await page.goto("/");

    await expect(page).toHaveURL(/\/projects\/new$/);
    await expect(page.locator('.workflow [aria-current="step"]')).toHaveCount(
      1,
    );
    await expect(page.locator('.workflow [aria-current="step"]')).toContainText(
      "Setup",
    );
    await expect(page.locator(".project-name")).toHaveText("New Project");
    await expect(page.getByLabel("Project name")).toHaveValue("New Project");
  });

  await test.step("Render the setup preview", async () => {
    const previewResponse = await request.get("/setup/preview.svg?format_id=1");
    expect(previewResponse.ok()).toBeTruthy();
    expect(previewResponse.headers()["content-type"]).toContain(
      "image/svg+xml",
    );
    await expect(page.locator("#setup-preview")).toBeVisible();
    await expect
      .poll(() =>
        page.locator("#setup-preview").evaluate((image) => image.naturalWidth),
      )
      .toBeGreaterThan(0);
  });

  await test.step("Create a named project", async () => {
    await page.locator(".project-picker").click();
    await expect(
      page.getByRole("link", { name: "＋ New project" }),
    ).toBeVisible();
    await page.locator(".project-picker").click();
    await page.getByLabel("Project name").fill("E2E Album");
    await page.getByRole("button", { name: "Save" }).click();
  });

  await test.step("Verify the created project and workflow alignment", async () => {
    await expect(page).toHaveURL(/\/projects\/1$/);
    await expect(page.locator(".project-name")).toHaveText("E2E Album");
    // The form-backed Assign step stays aligned and evenly spaced with the other steps.
    const dots = await page
      .locator(".workflow .step-dot")
      .evaluateAll((elements) =>
        elements.map((element) => {
          const bounds = element.getBoundingClientRect();
          return { x: bounds.x + bounds.width / 2, y: bounds.y };
        }),
      );
    expect(dots).toHaveLength(5);
    expect(
      Math.max(...dots.map((dot) => dot.y)) -
        Math.min(...dots.map((dot) => dot.y)),
    ).toBeLessThan(1);
    const spacing = dots.slice(1).map((dot, index) => dot.x - dots[index].x);
    expect(Math.max(...spacing) - Math.min(...spacing)).toBeLessThan(1);
    await page.locator(".project-picker").click();
    await expect(
      page.getByRole("link", { name: "E2E Album 0 pages" }),
    ).toBeVisible();
    await page.locator(".project-picker").click();
  });

  await test.step("Rename the project", async () => {
    await page.getByLabel("Project name").fill("Renamed Album");
    await page.getByRole("button", { name: "Save" }).click();
  });

  await test.step("Verify the renamed project in the picker", async () => {
    await expect(page).toHaveURL(/\/projects\/1$/);
    await expect(page.locator(".project-name")).toHaveText("Renamed Album");
    await page.locator(".project-picker").click();
    await expect(
      page.getByRole("link", { name: "Renamed Album 0 pages" }),
    ).toBeVisible();
  });
});
