const { test, expect } = require("@playwright/test");

test("builds event pages once and persists manual assignments", async ({
  page,
  request,
}) => {
  let projectPath;

  await test.step("Create a book and import demo photos", async () => {
    const response = await request.post("/projects", {
      form: { name: "Event Book", format_id: "1" },
      maxRedirects: 0,
    });
    expect(response.status()).toBe(303);
    projectPath = response.headers().location;
    await page.goto(`${projectPath}/import`);
    await page.getByRole("button", { name: "Use demo photos" }).click();
    await expect(page.locator(".photo-row")).toHaveCount(20);
  });

  await test.step("Build event pages from favorites and included photos", async () => {
    // Each favorite takes its own page, while ordinary photos remain grouped by event.
    for (const name of ["Beach-01.png", "Beach-02.png"]) {
      await page
        .getByRole("button", { name: `Star ${name}`, exact: true })
        .click();
      await expect(
        page.getByRole("button", { name: `Star ${name}`, exact: true }),
      ).toHaveAttribute("aria-pressed", "true");
    }
    await page
      .getByRole("button", { name: "Include Harbor-04.png", exact: true })
      .click();
    await expect(
      page.getByRole("button", { name: "Include Harbor-04.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "false");
    await page.getByRole("button", { name: "Assign →", exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${projectPath}/assign$`));
    await expect(page.locator('.workflow [aria-current="step"]')).toHaveCount(
      1,
    );
    await expect(page.locator('.workflow [aria-current="step"]')).toContainText(
      "Assign",
    );
    await expect(page.locator(".book-page")).toHaveCount(7);
    await expect(page.locator(".spread-card-head")).toHaveCount(0);
    await expect(page.locator(".assign-photo")).toHaveCount(19);
    await expect(page.locator(".tray-photo")).toHaveCount(0);
    await expect(
      page.getByRole("link", { name: "Layout →", exact: true }),
    ).toBeVisible();
    await expect(
      page.locator(".book-page").first().locator(".assign-photo"),
    ).toHaveCount(1);
    await expect(
      page.locator(".book-page").nth(1).locator(".assign-photo"),
    ).toHaveCount(1);
    await expect(
      page.locator(".book-page").first().locator(".favorite"),
    ).toHaveCount(1);
    await expect(
      page.getByRole("img", { name: "Harbor-04.png", exact: true }),
    ).toHaveCount(0);
    await page.screenshot({ path: "build/assign-desktop.png", fullPage: true });
    await expect(page.getByRole("button", { name: /Actions for/ })).toHaveCount(
      0,
    );
  });

  await test.step("Persist an unassigned photo across reload", async () => {
    await page
      .getByRole("img", { name: "Beach-01.png", exact: true })
      .dragTo(page.locator("#unassigned-tray"));
    await expect(page.locator(".tray-photo")).toHaveCount(1);
    await expect(
      page.getByRole("button", { name: "Layout →", exact: true }),
    ).toBeDisabled();
    await expect(
      page.locator(".workflow .step.disabled").filter({ hasText: "Layout" }),
    ).toBeVisible();
    const blockedLayout = await request.get(`${projectPath}/layout`, {
      maxRedirects: 0,
    });
    expect(blockedLayout.status()).toBe(303);
    expect(blockedLayout.headers().location).toBe(`${projectPath}/assign`);
    await page.reload();
    await expect(page.locator(".book-page")).toHaveCount(7);
    await expect(page.locator(".tray-photo")).toHaveCount(1);
  });

  await test.step("Split a page and preserve the new empty pages", async () => {
    await expect(page.getByRole("button", { name: /Add page/ })).toHaveCount(0);
    await page
      .getByRole("button", { name: "Split page 1", exact: true })
      .click();
    await expect(page.locator(".book-page")).toHaveCount(8);
    await expect(
      page.locator(".book-page").nth(0).locator(".assign-photo"),
    ).toHaveCount(0);
    await expect(
      page.locator(".book-page").nth(1).locator(".assign-photo"),
    ).toHaveCount(0);
    await page.locator(".project-picker").click();
    await expect(
      page.getByRole("link", { name: "Event Book 8 pages", exact: true }),
    ).toBeVisible();
    await page.locator(".project-picker").click();
    await page.reload();
    await expect(page.locator(".book-page")).toHaveCount(8);
  });

  await test.step("Move a photo between split and existing pages", async () => {
    const splitPageID = await page
      .locator(".book-page")
      .nth(1)
      .getAttribute("data-page-id");
    const splitPage = page.locator(`[data-page-id="${splitPageID}"]`);
    await splitPage.scrollIntoViewIfNeeded();
    await page
      .locator(".tray-photo img")
      .dragTo(splitPage.locator(".page-empty"));
    await expect(
      splitPage.getByRole("img", { name: "Beach-01.png", exact: true }),
    ).toBeVisible();
    await expect(page.locator(".tray-photo")).toHaveCount(0);
    await expect(
      page.getByRole("link", { name: "Layout →", exact: true }),
    ).toBeVisible();
    const existingPageID = await page
      .locator(".book-page")
      .nth(2)
      .getAttribute("data-page-id");
    const existingPage = page.locator(`[data-page-id="${existingPageID}"]`);
    await splitPage
      .getByRole("img", { name: "Beach-01.png", exact: true })
      .dragTo(existingPage.locator(".page-photos"));
    await expect(
      existingPage.getByRole("img", { name: "Beach-01.png", exact: true }),
    ).toBeVisible();
    await expect(splitPage.locator(".assign-photo")).toHaveCount(0);
    const firstPage = page.locator(".book-page").first();
    await firstPage.scrollIntoViewIfNeeded();
    await existingPage
      .getByRole("img", { name: "Beach-01.png", exact: true })
      .dragTo(firstPage.locator(".page-empty"));
    await expect(
      firstPage.getByRole("img", { name: "Beach-01.png", exact: true }),
    ).toBeVisible();
  });

  await test.step("Omit and restore an unassigned photo", async () => {
    const firstPage = page.locator(".book-page").first();
    await firstPage
      .getByRole("img", { name: "Beach-01.png", exact: true })
      .dragTo(page.locator("#unassigned-tray"));
    await page
      .getByRole("button", {
        name: "Hide Beach-01.png from assignment",
        exact: true,
      })
      .click();
    await expect(
      page.getByRole("img", { name: "Beach-01.png", exact: true }),
    ).toHaveCount(0);
    await expect(page.locator(".tray-photo")).toHaveCount(0);
    await expect(
      page.getByRole("link", { name: "Layout →", exact: true }),
    ).toBeVisible();
    await page.getByRole("link", { name: /Import/ }).click();
    await expect(
      page.getByRole("button", { name: "Include Beach-01.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "false");
    await page
      .getByRole("button", { name: "Include Beach-01.png", exact: true })
      .click();
    await expect(
      page.getByRole("button", { name: "Include Beach-01.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
    await page.getByRole("button", { name: "Assign →", exact: true }).click();
    await expect(page.locator(".tray-photo")).toHaveCount(1);
    await expect(
      page.getByRole("button", { name: "Layout →", exact: true }),
    ).toBeDisabled();
  });

  await test.step("Remove a page and rebuild assignments", async () => {
    await page
      .getByRole("button", { name: "Remove page 1", exact: true })
      .click();
    await expect(page.locator(".book-page")).toHaveCount(7);
    await expect(page.locator(".tray-photo")).toHaveCount(1);
    await page
      .getByRole("button", { name: "Auto Assign", exact: true })
      .click();
    await expect(page.locator(".tray-photo")).toHaveCount(0);
    await expect(
      page.getByRole("link", { name: "Layout →", exact: true }),
    ).toBeVisible();
    await expect(page.locator(".book-page")).toHaveCount(7);
    await expect(
      page
        .locator(".book-page")
        .first()
        .getByRole("img", { name: "Beach-01.png", exact: true }),
    ).toBeVisible();
  });
});

test("fully unassigned books rebuild on entry but remain editable during the current visit", async ({
  page,
  request,
}) => {
  let projectPath;

  await test.step("Create a project with one included photo", async () => {
    const response = await request.post("/projects", {
      form: { name: "Rebuild Book", format_id: "1" },
      maxRedirects: 0,
    });
    projectPath = response.headers().location;
    await page.goto(`${projectPath}/import`);
    await page.getByRole("button", { name: "Use demo photos" }).click();
    await expect(page.locator(".photo-row")).toHaveCount(20);
    const omitURLs = await page
      .locator(".photo-inclusion")
      .evaluateAll((forms) => forms.map((form) => form.action));
    // Keep one included photo so the last-assignment transitions are explicit.
    for (const url of omitURLs.slice(1)) {
      const omitted = await request.post(url, {
        form: { value: "on" },
        maxRedirects: 0,
      });
      expect(omitted.status()).toBe(303);
    }
  });

  await test.step("Rebuild a fully unassigned book on reload", async () => {
    await page.getByRole("button", { name: "Assign →", exact: true }).click();
    await expect(page.locator(".book-page")).toHaveCount(1);
    await page
      .getByRole("img", { name: "Beach-01.png", exact: true })
      .dragTo(page.locator("#unassigned-tray"));
    await expect(page.locator(".tray-photo")).toHaveCount(1);
    await expect(page.locator(".book-page .assign-photo")).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "Build initial pages", exact: true }),
    ).toHaveCount(0);
    await page.reload();
    await expect(page.locator(".tray-photo")).toHaveCount(0);
    await expect(page.locator(".book-page .assign-photo")).toHaveCount(1);
  });

  await test.step("Rebuild after removing every page", async () => {
    await page
      .getByRole("button", { name: "Remove page 1", exact: true })
      .click();
    await expect(page.locator(".book-page")).toHaveCount(0);
    await expect(page.locator(".tray-photo")).toHaveCount(1);
    await page
      .getByRole("navigation", { name: "Book creation progress" })
      .getByRole("link", { name: /Import/ })
      .click();
    await page.getByRole("button", { name: "Assign →", exact: true }).click();
    await expect(page.locator(".book-page")).toHaveCount(1);
    await expect(page.locator(".tray-photo")).toHaveCount(0);
  });
});
