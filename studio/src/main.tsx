import { installLanguage } from './language';

// Preset titles and metric labels are initialized when their modules load.
async function start() {
  try {
    const response = await fetch('/language.json');
    if (response.ok) installLanguage(await response.json());
  } catch {
    // Older Bridge versions and missing packs use the built-in Russian UI.
  }
  await import('./renderRoot');
}
void start();
