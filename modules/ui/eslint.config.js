import js from '@eslint/js'
import svelte from 'eslint-plugin-svelte'
import globals from 'globals'
import tseslint from 'typescript-eslint'

export default tseslint.config(
  js.configs.recommended,
  ...tseslint.configs.recommended,
  ...svelte.configs.recommended,
  {
    languageOptions: { globals: globals.browser },
    rules: {
      '@typescript-eslint/no-explicit-any': 'off',
      // No exceptions: services lint their copies with rules of their own.
      '@typescript-eslint/no-unused-vars': 'error',
      // svelte-check knows the types' names, eslint doesn't.
      'no-undef': 'off',
      // Links are plain; the service's router handles them.
      'svelte/no-navigation-without-resolve': 'off',
      // Only where rows can move or go away is a key needed; svelte-check can't tell either.
      'svelte/require-each-key': 'off',
      // Server data is replaced, not changed in place.
      'svelte/prefer-svelte-reactivity': 'off',
    },
  },
  {
    files: ['**/*.svelte', '**/*.svelte.ts'],
    languageOptions: { parserOptions: { parser: tseslint.parser } },
  },
)
