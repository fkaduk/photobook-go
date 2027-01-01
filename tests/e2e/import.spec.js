const { test, expect } = require("@playwright/test");
const fs = require("node:fs/promises");
const path = require("node:path");

// Native file dropping needs trusted browser input, not a synthetic DOM drop event.
async function dropNativeFile(page, filePath) {
  const input = page.locator("#photo-files");
  await input.scrollIntoViewIfNeeded();
  const bounds = await input.boundingBox();
  const session = await page.context().newCDPSession(page);
  try {
    const data = { items: [], files: [filePath], dragOperationsMask: 1 };
    // Drop over the descriptive area, away from the Choose photos decoration.
    const x = bounds.x + bounds.width / 3;
    const y = bounds.y + bounds.height / 2;
    for (const type of ["dragEnter", "dragOver", "drop"]) {
      await session.send("Input.dispatchDragEvent", { type, x, y, data });
    }
  } finally {
    await session.detach();
  }
}

test("imports photos, persists flags, skips duplicates and removes files", async ({
  page,
  request,
}, testInfo) => {
  let projectPath;
  let firstURL;
  let firstPNG;
  let secondPNG;

  await test.step("Create a project and open its empty importer", async () => {
    const created = await request.post("/projects", {
      form: { name: "Photo Album", format_id: "1" },
      maxRedirects: 0,
    });
    expect(created.status()).toBe(303);
    projectPath = created.headers().location;
    await page.goto(projectPath);
    await page.getByRole("link", { name: "Import →" }).click();
    await expect(page.locator(".empty-photos")).toBeVisible();
    await expect(page.locator("#photo-upload-help")).toContainText(
      "JPEG or PNG.",
    );
    await expect(page.locator('.workflow [aria-current="step"]')).toHaveCount(
      1,
    );
    await expect(page.locator('.workflow [aria-current="step"]')).toContainText(
      "Import",
    );
  });

  await test.step("Prevent proceeding when no photos are imported", async () => {
    await expect(page.getByRole("button", { name: "Edit →" })).toBeDisabled();
    await expect(
      page.locator(".workflow .step.disabled .step-label"),
    ).toHaveText(["Edit", "Assign", "Layout", "Cover"]);
    for (const route of [
      { method: "get", suffix: "/assign" },
      { method: "post", suffix: "/assign/initialize" },
      { method: "get", suffix: "/layout" },
    ]) {
      const response = await request[route.method](
        `${projectPath}${route.suffix}`,
        {
          maxRedirects: 0,
        },
      );
      expect(response.status()).toBe(303);
      expect(response.headers().location).toBe(`${projectPath}/import`);
    }
  });

  await test.step("Import demo photos with capture metadata", async () => {
    await page.getByRole("button", { name: "Use demo photos" }).click();
    await expect(page.locator(".photo-row")).toHaveCount(20);
    await expect(page.locator(".action-heading")).toHaveText([
      "Favorite",
      "Cover",
      "Included",
      "Remove",
    ]);
    await expect(
      page.getByRole("button", { name: "Include Beach-01.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
    await expect(
      page.getByRole("button", { name: "Star Beach-01.png", exact: true }),
    ).toHaveAttribute("title", "Give this photo more space on its page");
    await expect(page.locator(".photo-meta").first()).toContainText(
      "18 Jul 2026",
    );
    const images = page.locator(".photo-thumb");
    firstURL = await images.nth(0).getAttribute("src");
    const secondURL = await images.nth(1).getAttribute("src");
    firstPNG = await (await request.get(firstURL)).body();
    secondPNG = await (await request.get(secondURL)).body();
    await expect
      .poll(() => images.first().evaluate((image) => image.naturalWidth))
      .toBeGreaterThan(0);
  });

  await test.step("Skip duplicate demo imports", async () => {
    await page.getByRole("button", { name: "Use demo photos" }).click();
    await expect(page.locator(".photo-row")).toHaveCount(20);
  });

  await test.step("Update flags without replacing thumbnails", async () => {
    await page.getByRole("link", { name: "Gallery", exact: true }).click();
    await page.screenshot({ path: "build/import-gallery.png", fullPage: true });
    const previewBeforeToggle = await page
      .locator(".photo-thumb")
      .first()
      .elementHandle();
    let thumbnailRequests = 0;
    const trackThumbnails = (browserRequest) => {
      if (browserRequest.url().endsWith(firstURL)) thumbnailRequests++;
    };
    page.on("request", trackThumbnails);
    try {
      await page
        .getByRole("button", { name: "Star Beach-01.png", exact: true })
        .click();
      await expect(page).toHaveURL(/import\?view=gallery$/);
      await expect(
        page.getByRole("button", { name: "Star Beach-01.png", exact: true }),
      ).toHaveAttribute("aria-pressed", "true");
      await page
        .getByRole("button", { name: "Include Beach-01.png", exact: true })
        .click();
      await expect(
        page.getByRole("button", { name: "Include Beach-01.png", exact: true }),
      ).toHaveAttribute("aria-pressed", "false");
      expect(
        await previewBeforeToggle.evaluate((image) => image.isConnected),
      ).toBe(true);
      expect(thumbnailRequests).toBe(0);
    } finally {
      page.off("request", trackThumbnails);
      await previewBeforeToggle.dispose();
    }
    await page.reload();
    await expect(
      page.getByRole("button", { name: "Star Beach-01.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
    await expect(
      page.getByRole("button", { name: "Include Beach-01.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "false");
    await page
      .getByRole("button", { name: "Include Beach-01.png", exact: true })
      .click();
    await expect(
      page.getByRole("button", { name: "Include Beach-01.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
    await page.reload();
    await expect(
      page.getByRole("button", { name: "Include Beach-01.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "true");
  });

  await test.step("Recover from a failed partial update", async () => {
    const favoriteRoute = `**${projectPath}/photos/*/favorite*`;
    await page.route(favoriteRoute, (route) =>
      route.fulfill({
        status: 500,
        contentType: "text/plain",
        body: "Internal Server Error",
      }),
    );
    try {
      await page
        .getByRole("button", { name: "Star Beach-01.png", exact: true })
        .click();
      await expect(page.locator("#photo-action-error")).toBeVisible();
      await expect(
        page.getByRole("button", { name: "Star Beach-01.png", exact: true }),
      ).toHaveAttribute("aria-pressed", "true");
    } finally {
      await page.unroute(favoriteRoute);
    }
    await page
      .getByRole("button", { name: "Star Beach-01.png", exact: true })
      .click();
    await expect(
      page.getByRole("button", { name: "Star Beach-01.png", exact: true }),
    ).toHaveAttribute("aria-pressed", "false");
    await expect(page.locator("#photo-action-error")).toBeHidden();
  });

  await test.step("Show upload activity and report invalid files", async () => {
    await expect(page.locator("#upload-progress")).toBeHidden();
    await page.locator("#upload-form").evaluate((form) => {
      form.addEventListener(
        "submit",
        () => {
          // Record the indicator's state before native submission replaces the page.
          const progress = form.querySelector("#upload-progress progress");
          const visible =
            progress.matches(":indeterminate") && progress.checkVisibility();
          sessionStorage.setItem("visibleUploadProgress", String(visible));
        },
        { once: true },
      );
    });
    await page.getByLabel("Choose photos", { exact: true }).setInputFiles([
      { name: "Selected.png", mimeType: "image/png", buffer: firstPNG },
      {
        name: "Broken.jpg",
        mimeType: "image/jpeg",
        buffer: Buffer.from("not an image"),
      },
    ]);
    await expect(page.locator(".photo-row")).toHaveCount(21);
    expect(
      await page.evaluate(() =>
        sessionStorage.getItem("visibleUploadProgress"),
      ),
    ).toBe("true");
    await expect(page.locator("#upload-progress")).toBeHidden();
    await expect(page.locator("ul.import-errors")).toContainText("Broken.jpg");
    await expect(
      page.locator(".photo-row").filter({ hasText: "Selected.png" }),
    ).toContainText("Unknown");
  });

  await test.step("Import a natively dropped file", async () => {
    const droppedFile = testInfo.outputPath("Dropped.png");
    await fs.mkdir(path.dirname(droppedFile), { recursive: true });
    await fs.writeFile(droppedFile, secondPNG);
    await dropNativeFile(page, droppedFile);
    await expect(page.locator(".photo-row")).toHaveCount(22);
    await page.getByRole("link", { name: "List", exact: true }).click();
    await page.screenshot({ path: "build/import-desktop.png", fullPage: true });
  });

  await test.step("Remove an imported photo and its file", async () => {
    await page
      .getByRole("button", {
        name: "Remove Beach-01.png from project",
        exact: true,
      })
      .click();
    await expect(page.locator(".photo-row")).toHaveCount(21);
    expect((await request.get(firstURL)).status()).toBe(404);
  });

  await test.step("Navigate views and toggle photos without JavaScript", async () => {
    const nativeContext = await page
      .context()
      .browser()
      .newContext({ javaScriptEnabled: false });
    try {
      const nativePage = await nativeContext.newPage();
      await nativePage.goto(page.url());
      await nativePage
        .getByRole("link", { name: "Gallery", exact: true })
        .click();
      await expect(nativePage.locator(".import-list")).toHaveClass(/gallery/);
      await nativePage
        .getByRole("button", { name: "Star Beach-02.png", exact: true })
        .click();
      await expect(
        nativePage.getByRole("button", {
          name: "Star Beach-02.png",
          exact: true,
        }),
      ).toHaveAttribute("aria-pressed", "true");
      await nativePage
        .getByRole("button", { name: "Include Beach-02.png", exact: true })
        .click();
      await expect(
        nativePage.getByRole("button", {
          name: "Include Beach-02.png",
          exact: true,
        }),
      ).toHaveAttribute("aria-pressed", "false");
      await nativePage.getByRole("link", { name: "List", exact: true }).click();
      await expect(nativePage.locator(".import-list")).not.toHaveClass(
        /gallery/,
      );
    } finally {
      await nativeContext.close();
    }
  });

  await test.step("Prevent proceeding when every photo is excluded", async () => {
    await page.reload();
    const includedForms = page.locator(
      '.photo-inclusion:has(button[aria-pressed="true"])',
    );
    const exclusionURLs = await includedForms.evaluateAll((forms) =>
      forms.map((form) => form.action),
    );
    expect(exclusionURLs.length).toBeGreaterThan(0);
    for (const url of exclusionURLs.slice(1)) {
      const response = await request.post(url, {
        form: { value: "on" },
        maxRedirects: 0,
      });
      expect(response.status()).toBe(303);
    }
    await page.reload();
    await expect(includedForms).toHaveCount(1);
    await expect(page.getByRole("button", { name: "Assign →" })).toHaveCount(0);
    await expect(page.getByRole("link", { name: "Edit →" })).toBeVisible();
    await includedForms.getByRole("button").click();
    await expect(
      page.locator(".workflow .step.disabled .step-label"),
    ).toHaveText(["Assign", "Layout", "Cover"]);
  });
});
