import { defineConfig, globalIgnores } from "eslint/config";
import js from "@eslint/js";
import tseslint from "typescript-eslint";

export default defineConfig([
  js.configs.recommended,
  ...tseslint.configs.recommended,

  globalIgnores(["node_modules/**", ".next/**", "out/**", "build/**", "dist/**"]),

  // k6 load-test scripts: declare k6 built-in globals so no-undef passes.
  {
    files: ["k6/**/*.js"],
    languageOptions: {
      globals: {
        __ENV: "readonly",
        __VU: "readonly",
        __ITER: "readonly",
        __EXECUTION_CONTEXT: "readonly",
        console: "readonly",
        open: "readonly",
      },
    },
    rules: {
      "no-console": "off",
    },
  },

  {
    rules: {
      /**
       * JavaScript
       */
      "no-unreachable": "error",
      "no-dupe-keys": "error",
      "no-constant-condition": "error",

      /**
       * Best Practices
       */
      "no-console": [
        "warn",
        {
          allow: ["warn", "error"],
        },
      ],
    },
  },
]);
