// One-shot database job: set up an empty database, run instance and workspace upgrades, register
// the cron jobs. Run it once per release, before the server and worker start:
//   docker run --rm <image> /app/migrate.mjs     (needs PG_DATABASE_URL and REDIS_URL)
import { spawnSync } from 'node:child_process';
import pg from 'pg';

const node = (...args) =>
  spawnSync(process.execPath, args, { stdio: 'inherit', cwd: '/app/packages/twenty-server' }).status;
const cmd = (...args) => node('dist/command/command', ...args);
const must = (status) => status && process.exit(status);

const db = new pg.Client({ connectionString: process.env.PG_DATABASE_URL });
await db.connect();
const { rows } = await db.query(
  "SELECT EXISTS (SELECT 1 FROM information_schema.schemata WHERE schema_name = 'core') AS e",
);
await db.end();

if (!rows[0].e) {
  must(node('dist/database/scripts/setup-db.js'));
  must(cmd('run-instance-commands', '--force', '--include-slow'));
}
cmd('cache:flush'); // best effort, as upstream's entrypoint
must(cmd('upgrade'));
cmd('cache:flush');
must(cmd('cron:register:all'));
