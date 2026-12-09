// Builds the Worker for cf build and cf deploy; the Worker itself is
// configured in cloudflare.config.ts, which the plugin loads.
import { cloudflare } from "@cloudflare/vite-plugin";
import { defineConfig } from "vite";

export default defineConfig({
	plugins: [cloudflare()],
});
