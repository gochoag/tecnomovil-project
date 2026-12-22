import { fileURLToPath } from 'node:url';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

// Vista completa de los mocks de design/, con los componentes reales de web/src (task mock).
const design = fileURLToPath(new URL('../../design', import.meta.url));

export default defineConfig({
	plugins: [
		sveltekit({
			adapter: adapter({ fallback: 'index.html' }),
			files: { routes: design },
			// Aparte de task dev, que puede estar encendido.
			outDir: '.svelte-kit-mock'
		}),
		// Fuera de web/, Vite no detecta los mocks nuevos.
		{ name: 'watch-design', configureServer: ({ watcher }) => void watcher.add(design) }
	],
	cacheDir: 'node_modules/.vite-mock',
	resolve: { alias: { '#lib': fileURLToPath(new URL('../src/lib', import.meta.url)) } },
	server: {
		port: 4500,
		strictPort: true,
		fs: { allow: [design] },
		// La API solo acepta el origen de la web: los mocks la llaman por este mismo puerto.
		proxy: { '/api': { target: 'http://localhost:8090', rewrite: (path) => path.slice(4) } }
	}
});
