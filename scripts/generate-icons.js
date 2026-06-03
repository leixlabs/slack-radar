// Generate PNG icons from icon.svg
// Usage: node scripts/generate-icons.js

const sharp = require('sharp');
const path = require('path');
const fs = require('fs');

const sizes = [16, 48, 128];
const src = path.join(__dirname, '..', 'extension', 'icon.svg');
const outDir = path.join(__dirname, '..', 'extension', 'icons');

if (!fs.existsSync(outDir)) {
  fs.mkdirSync(outDir, { recursive: true });
}

async function generate() {
  for (const size of sizes) {
    const outPath = path.join(outDir, `icon-${size}.png`);
    await sharp(src)
      .resize(size, size)
      .png()
      .toFile(outPath);
    console.log(`  ✓ icon-${size}.png`);
  }
}

generate().catch(err => {
  console.error('Generation failed:', err);
  process.exit(1);
});
