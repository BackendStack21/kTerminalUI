// Makes the pictures in docs that take a browser to draw: the card that social media
// show for a link, and the icon for home screens. Needs Playwright.
//
//	go run ./internal/site -card | node internal/site/card.js
const { chromium } = require("playwright");

(async () => {
  let html = "";
  for await (const part of process.stdin) html += part;
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: 1200, height: 900 } });
  await page.setContent(html);
  await page.evaluate(() => document.fonts.ready);
  await page.screenshot({ path: "docs/card.png", clip: { x: 0, y: 0, width: 1200, height: 630 } });
  await page.screenshot({ path: "docs/icon.png", clip: { x: 0, y: 700, width: 180, height: 180 } });
  await browser.close();
})();
