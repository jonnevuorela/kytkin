import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import commonjs from '@rollup/plugin-commonjs';
import json from '@rollup/plugin-json';
import { nodeResolve } from '@rollup/plugin-node-resolve';
import replace from '@rollup/plugin-replace';
import typescript from '@rollup/plugin-typescript';
import del from 'rollup-plugin-delete';
import externalGlobals from 'rollup-plugin-external-globals';
import importAssets from 'rollup-plugin-import-assets';

const manifest = JSON.parse(readFileSync(new URL('./plugin.json', import.meta.url), 'utf8'));
const coreClient = fileURLToPath(new URL('../client/core/src/client.ts', import.meta.url));

const coreAlias = {
  name: 'kytkin-core-alias',
  resolveId(source) {
    if (source === '@kytkin/core/client') return coreClient;
    return null;
  },
};

export default {
  input: './src/index.tsx',
  plugins: [
    del({ targets: './dist/*', force: true }),
    coreAlias,
    typescript({
      include: ['src/**/*.ts', 'src/**/*.tsx', '../client/core/src/**/*.ts', '../client/core/src/**/*.tsx'],
      filterRoot: process.cwd(),
    }),
    json(),
    commonjs(),
    nodeResolve({ browser: true }),
    externalGlobals({
      react: 'SP_REACT',
      'react/jsx-runtime': 'SP_JSX',
      'react-dom': 'SP_REACTDOM',
      '@decky/ui': 'DFL',
      '@decky/manifest': JSON.stringify(manifest),
    }),
    replace({
      preventAssignment: false,
      'process.env.NODE_ENV': JSON.stringify(process.env.NODE_ENV || 'production'),
    }),
    importAssets({
      publicPath: `http://127.0.0.1:1337/plugins/${manifest.name}/`,
    }),
  ],
  context: 'window',
  external: ['react', 'react-dom', '@decky/ui'],
  treeshake: {
    pureExternalImports: {
      pure: ['@decky/ui', '@decky/api'],
    },
    preset: 'smallest',
  },
  output: {
    dir: 'dist',
    format: 'esm',
    sourcemap: true,
    exports: 'default',
  },
};
