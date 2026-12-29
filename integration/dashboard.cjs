const { chromium } = require('playwright');
const assert = require('node:assert/strict');

async function testDashboard() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_BIN });
  try {
    const page = await browser.newPage();
    const errors = [];
    page.setDefaultTimeout(10000);
    page.on('pageerror', error => errors.push(error.message));
    page.on('response', response => {
      if (response.status() >= 400 && response.url().includes('/api/')) {
        errors.push(response.status() + ' ' + response.url());
      }
    });
    await page.goto(process.argv[2]);
    await page.locator('#repository-name').fill('example/demo');
    await page.locator('#repository-id').fill('123');
    await page.locator('#project-name').fill('browser-demo');
    await page.click('#project-form button');
    await page.getByRole('link', { name: 'browser-demo.pushpad.local' }).waitFor();
    await page.click('summary');
    await page.fill('details input[name=branch]', 'staging');
    await page.click('details button.primary');
    await page.locator('.project-title .badge').filter({ hasText: 'staging' }).waitFor();
    await page.fill('[id^=sha-]', 'invalid');
    await page.click('[data-deploy]');
    await page.locator('#notice.error').waitFor();
    await page.fill('[id^=sha-]', 'a'.repeat(40));
    await page.click('[data-deploy]');
    await page.locator('#deployment-status').filter({ hasText: 'queued' }).waitFor();
    await page.click('#cancel-deployment');
    await page.locator('#deployment-status').filter({ hasText: 'cancelled' }).waitFor();
    await page.reload();
    await page.locator('.history-row').filter({ hasText: 'cancelled' }).waitFor();
    await page.click('summary');
    page.once('dialog', dialog => dialog.accept());
    await page.click('details button[type=button]');
    await page.getByText(/Removal pending|No projects yet/).waitFor();
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}
testDashboard().catch(error => { console.error(error); process.exitCode = 1; });
