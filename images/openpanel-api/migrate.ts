// One-shot, run once per release before the api and worker start: Prisma migrations, then the
// ClickHouse code migrations. Needs DATABASE_URL, DATABASE_URL_DIRECT, CLICKHOUSE_URL, REDIS_URL:
//   docker run --rm <image> /app/migrate.ts
const run = async (...cmd: string[]) => {
  const p = Bun.spawn(cmd, { cwd: '/app/packages/db', stdio: ['inherit', 'inherit', 'inherit'] });
  if (await p.exited) process.exit(1);
};

await run(process.execPath, '/opt/prisma/node_modules/prisma/build/index.js', 'migrate', 'deploy');
await run(process.execPath, 'scripts/migrate-code.ts');
