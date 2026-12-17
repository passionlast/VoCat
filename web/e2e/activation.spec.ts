import { expect, test } from "@playwright/test";

test.use({ baseURL: "https://127.0.0.1:17475", viewport: { width: 1366, height: 900 } });

test("manually dials 200, sends an IVR key, and hangs up the selected reader", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("vocat_disclaimer_agreed_at", String(Date.now())));
  await page.route("**/api/devices", (route) => route.fulfill({ json: { data: { devices: [{ id: "reader-1", name: "2degrees CCID", running: true, healthy: true }] } } }));
  const call = { id: "activation-call", number: "200", direction: "outgoing", state: "active", media_ready: true, codec: "PCMA" };
  let dialed = false;
  await page.route("**/api/devices/reader-1/calls", (route) => route.fulfill({ json: { data: { calls: dialed ? [call] : [] } } }));
  const operations: { path: string; body: unknown }[] = [];
  await page.route("**/api/devices/reader-1/calls/*", (route) => {
    const path = new URL(route.request().url()).pathname;
    operations.push({ path, body: route.request().postDataJSON() });
    if (path.endsWith("/dial")) dialed = true;
    return route.fulfill({ status: 202, json: { data: { accepted: true, call } } });
  });
  await page.goto("/login?redirect=%2Fcalls");
  await page.locator('input[autocomplete="username"]').fill("admin");
  await page.locator('input[autocomplete="current-password"]').fill("browser-test-local-password");
  await page.getByRole("button", { name: "Sign In", exact: true }).click();
  await page.getByRole("button", { name: "2degrees activation", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("combobox").first()).toHaveValue("reader-1");
  await dialog.getByRole("combobox").nth(1).selectOption("sip-user-phone");
  await dialog.getByRole("button", { name: "Dial 200", exact: true }).click();
  await expect(dialog.getByRole("status")).toHaveText("active");
  await expect(dialog.getByRole("button", { name: "Dial 200", exact: true })).toBeDisabled();
  await dialog.getByRole("button", { name: "1", exact: true }).click();
  await expect(dialog.getByRole("button", { name: "Hang Up", exact: true })).toBeEnabled();
  await page.screenshot({ path: "test-results/2degrees-activation.png", fullPage: true });
  await dialog.getByRole("button", { name: "Hang Up", exact: true }).click();
  await expect(dialog.getByRole("status")).toHaveText("ended");
  expect(operations).toEqual([
    { path: "/api/devices/reader-1/calls/dial", body: { number: "200", uri_scheme: "sip-user-phone" } },
    { path: "/api/devices/reader-1/calls/dtmf", body: { call_id: "activation-call", digit: "1" } },
    { path: "/api/devices/reader-1/calls/hangup", body: { call_id: "activation-call" } },
  ]);
});
