// Automan's telemetry backend (README.md). Deploy with cf deploy, from
// this folder. D1 migrations are in ./migrations, where cf d1 migrations
// apply looks by default.
import { bindings, defineConfig, triggers } from "cf/config";

export default defineConfig({
	accountId: "2a375ade1ba1c482f4161fdd95eef3b7",
	worker: {
		name: "automan-telemetry",
		compatibilityDate: "2026-11-07",
		entrypoint: "src/index.js",
		domains: ["telemetry.automan.run"],
		// 0.0.2 sends to the workers.dev address; keep it while that version
		// is in use.
		workersDev: true,
		// No Workers Logs: the Worker keeps nothing about requests beyond the
		// reports themselves.
		observability: {
			enabled: false,
		},
		// Deletes old reports every day (src/index.js, scheduled).
		triggers: [
			triggers.scheduled({
				schedule: "23 3 * * *",
			}),
		],
		env: {
			DB: bindings.d1({
				name: "automan-telemetry",
				id: "6ff48526-0e51-4de4-9df2-a3147285efd4",
			}),
			// A rough limit per address, so one client cannot flood the database.
			LIMITER: bindings.rateLimit({
				namespace: "4651",
				simple: {
					limit: 30,
					period: 60,
				},
			}),
		},
	},
});
