import parser from "@typescript-eslint/parser";
import reactHooks from "eslint-plugin-react-hooks";

export default [
    {
        files: ["src/**/*.{ts,tsx}", "test/**/*.mjs", "vite.config.ts"],
        languageOptions: { parser },
        plugins: { "react-hooks": reactHooks },
        rules: {
            curly: ["error", "all"],
            "react-hooks/rules-of-hooks": "error",
            "react-hooks/exhaustive-deps": "error",
        },
    },
];
