// The boot entrypoint for platforms without a job concept: with MIGRATE_ON_START=true it runs the
// migrations of migrate.ts first (exit 1 on failure), then starts the server as `bun run src/main.ts`
// does from /app/apps/api (ROLE=api|worker|all as upstream). main.ts installs its own SIGTERM/SIGINT
// handlers in this same process, so signals behave as under `bun run`.
//   /env-exec /usr/local/bin/bun /app/start.ts
import { migrate } from './migrate.ts';

if (process.env.MIGRATE_ON_START === 'true') await migrate();

process.chdir('/app/apps/api');
await import('/app/apps/api/src/main.ts');
