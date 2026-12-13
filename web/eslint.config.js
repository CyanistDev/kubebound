// UI lint rules. Run: python -I tests/run.py detailed --only ui-build (or `npx eslint .` in web/).
// typescript-eslint's recommended rules plus React's hook rules (they catch real bugs: hooks called conditionally,
// effects missing a dependency). Style is left to the code review.
import js from "@eslint/js";
import tseslint from "typescript-eslint";
import reactHooks from "eslint-plugin-react-hooks";
import globals from "globals";

export default tseslint.config(
  { ignores: ["dist/**", "node_modules/**"] },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ["src/**/*.{ts,tsx}"],
    languageOptions: { globals: globals.browser },
    plugins: { "react-hooks": reactHooks },
    rules: {
      "react-hooks/rules-of-hooks": "error",
      "react-hooks/exhaustive-deps": "error",
      // Unused names are errors; a leading _ marks one that is unused on purpose.
      "@typescript-eslint/no-unused-vars": ["error", { argsIgnorePattern: "^_", varsIgnorePattern: "^_", caughtErrors: "none" }],
      // One way to call the API and one way to show a failure.
      "no-restricted-globals": ["error", { name: "fetch", message: "Use api.get/post/put/delete/upload from src/api.ts (CSRF header, errors)." }],
      "no-restricted-syntax": ["error", {
        selector: "CallExpression[callee.object.name='notifications'][callee.property.name='show'] Property[key.name='color'][value.value='red']",
        message: "Use showError from src/notify.ts for failures.",
      }],
    },
  },
  {
    // The two places that implement those rules.
    files: ["src/api.ts", "src/notify.ts", "src/**/*.test.{ts,tsx}"],
    rules: { "no-restricted-globals": "off", "no-restricted-syntax": "off" },
  },
);
