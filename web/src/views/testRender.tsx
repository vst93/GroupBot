import { render } from "@testing-library/react";
import type { ReactElement } from "react";
import { PreferencesProvider } from "../lib/prefs";

// The app reads its theme and language from PreferencesProvider, so every test
// that mounts the shell must mount the provider too. This helper keeps that in
// one place instead of repeating it in each suite.
export function renderApp(ui: ReactElement = <App />) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

// renderWithPrefs is for suites that mount a component other than App but still
// need translation or theme context.
export function renderWithPrefs(ui: ReactElement) {
  return render(<PreferencesProvider>{ui}</PreferencesProvider>);
}

import { App } from "./App";
