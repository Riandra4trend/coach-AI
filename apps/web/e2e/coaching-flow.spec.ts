import { expect, test, type Page } from "@playwright/test";

/**
 * Drives the first complete coaching workflow against a live API and database:
 * sign in, create an academy and a team, add a player, build a plan, approve it,
 * schedule it, and see it on the calendar. Nothing here is mocked.
 */
function identity(label: string) {
  const unique = `${Date.now()}-${Math.floor(Math.random() * 100000)}`;
  return { email: `e2e-${label}-${unique}@example.test`, academy: `E2E Academy ${unique}`, team: `E2E U12 ${unique}` };
}

async function signInAndOnboard(page: Page, label: string) {
  const account = identity(label);
  await page.goto("/");
  const devSignIn = page.getByRole("button", { name: /Continue as local development user/i });
  const available = await devSignIn.waitFor({ state: "visible", timeout: 20_000 }).then(() => true).catch(() => false);
  if (!available) {
    test.skip(true, "Development sign-in is disabled on this deployment; set DEV_AUTH=true to run this suite.");
  }
  await page.getByLabel("Email").fill(account.email);
  await page.getByLabel("Display name").fill("End To End Coach");
  await devSignIn.click();

  await expect(page.getByRole("heading", { name: "Create your academy" })).toBeVisible();
  await page.getByLabel("Academy or club name").fill(account.academy);
  await page.getByLabel("Time zone").fill("Asia/Jakarta");
  await page.getByRole("button", { name: "Create academy" }).click();
  await expect(page.getByRole("combobox", { name: "Organization" })).toBeVisible();
  return account;
}

async function createTeam(page: Page, name: string) {
  await page.getByRole("link", { name: "Teams" }).click();
  await page.getByRole("button", { name: "Add team" }).click();
  await page.getByLabel("Team name").fill(name);
  await page.getByLabel("Age group").fill("U12");
  await page.getByLabel("Typical session length (minutes)").fill("60");
  await page.getByRole("button", { name: "Create team" }).click();
  await expect(page.getByRole("cell", { name })).toBeVisible();
}

test("a coach can go from sign-in to a scheduled session", async ({ page }) => {
  const account = await signInAndOnboard(page, "flow");
  await createTeam(page, account.team);

  await page.getByRole("link", { name: "Players" }).click();
  await page.getByRole("button", { name: "Add player" }).first().click();
  await page.getByLabel("First name").fill("Sample");
  await page.getByLabel("Last name").fill("Player One");
  await page.getByLabel("Shirt number").fill("7");
  await page.getByRole("button", { name: "Add player" }).last().click();
  await expect(page.getByText("Sample Player One")).toBeVisible();

  await page.getByRole("link", { name: "Training", exact: true }).click();
  await page.getByRole("button", { name: "New plan" }).click();
  await page.getByLabel("Session title *").fill("Receiving under pressure");
  await page.getByLabel("Primary objective *").fill("Improve first touch away from pressure");
  await page.getByLabel("Player count *").fill("12");
  await page.getByLabel("Why this session *").fill("The squad loses possession after receiving with a marker behind.");
  await page.getByLabel("Title *", { exact: true }).fill("Scanning activation");
  await page.getByLabel("Minutes *", { exact: true }).fill("30");
  await page.getByLabel("Objective *", { exact: true }).fill("Head up before the ball arrives");
  await page.getByLabel("Setup *", { exact: true }).fill("20x20m grid, groups of four");
  await page.getByLabel("Equipment", { exact: true }).fill("8 cones");
  await page.getByRole("button", { name: "Save as draft" }).click();

  const planLink = page.getByRole("link", { name: "Receiving under pressure" });
  await expect(planLink).toBeVisible();
  await planLink.click();
  await expect(page).toHaveURL(/\/training\/[0-9a-f-]{36}/);

  // A draft must be approved before it can be scheduled: that gate is the product's core rule.
  const approve = page.getByRole("button", { name: "Approve session" });
  await expect(approve).toBeVisible();
  await expect(page.getByRole("button", { name: "Add to calendar" })).toHaveCount(0);
  await approve.click();

  const schedule = page.getByRole("button", { name: "Add to calendar" });
  await expect(schedule).toBeVisible();
  await schedule.click();
  await page.getByRole("button", { name: "Schedule session" }).click();
  // A new academy has no inventory yet, so the scheduler reports the shortfall and keeps the
  // coach on the plan. The event itself is created either way.
  const shortfall = page.getByText("Scheduled, with an equipment shortfall.");
  await expect(shortfall.or(page.getByRole("heading", { name: "Calendar" }))).toBeVisible();
  // The scheduling dialog must finish closing before its overlay stops swallowing clicks.
  await expect(page.getByRole("dialog")).toHaveCount(0);
  if (await shortfall.isVisible()) {
    await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Calendar" }).click();
  }
  await expect(page).toHaveURL(/\/calendar/);
  await expect(page.getByText("Receiving under pressure").first()).toBeVisible();
});

test("the assistant answers or says it is not configured, and never schedules by itself", async ({ page }) => {
  const account = await signInAndOnboard(page, "coach");
  await createTeam(page, account.team);

  await page.getByRole("link", { name: "AI Coach" }).click();
  await expect(page.getByRole("heading", { name: "AI coach" })).toBeVisible();
  await expect(page.getByText(/never schedules, edits or deletes anything on its own/)).toBeVisible();

  const composer = page.getByPlaceholder(/Ask about training/);
  if (await page.getByText(/Gemini is not configured on this server/).isVisible().catch(() => false)) {
    await expect(composer).toBeDisabled();
    return;
  }
  await composer.fill("What should we train tomorrow?");
  await page.getByRole("button", { name: "Send" }).click();
  // Against live Gemini an answer can take a minute or more while overloaded models are retried
  // and replaced, and a key over its quota must produce an explanation. Either outcome is
  // acceptable; silence is not.
  const answered = page.locator(".message.assistant .body").filter({ hasText: /\S/ });
  const explained = page.getByRole("alert").filter({ hasText: /Gemini|assistant|quota|overloaded/i });
  await expect(answered.or(explained).first()).toBeVisible({ timeout: 240_000 });
});
