import React from "react";
import { createRoot } from "react-dom/client";
import { App } from "./views/App";
import {
  PreferencesProvider,
  applyPrefs,
  storedLocale,
  storedTheme,
} from "./lib/prefs";
import "./styles.css";
import "./dark-theme.css";

// Applied before the first render so a dark-theme or English user never sees a
// flash of the default theme or language.
applyPrefs(storedLocale(), storedTheme());

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <PreferencesProvider>
      <App />
    </PreferencesProvider>
  </React.StrictMode>,
);

if ("serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    void navigator.serviceWorker
      .register("/sw.js", { scope: "/" })
      .catch(() => undefined);
  });
}
