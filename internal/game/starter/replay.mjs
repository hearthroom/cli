import { readFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';
import { resolve } from 'node:path';

const [dir, core, logPath, repliesPath] = process.argv.slice(2);
const read = async path => JSON.parse(await readFile(path, 'utf8'));
const { createGame, hashState } = await import(pathToFileURL(resolve(dir, core)));
const { default: definition } = await import(pathToFileURL(resolve(dir, 'assets/game/definition.mjs')));
const record = logPath ? await read(logPath) : { seed: 'local', commands: [] };
const replay = Array.isArray(record) ? { seed: 'local', commands: record } : record;
if (typeof replay.seed !== 'string' || !Array.isArray(replay.commands)) {
  throw new Error('The log must contain a string seed and a commands array.');
}
const game = createGame(definition, {}, { seed: replay.seed });
for (const item of replay.commands) {
  const result = game.dispatch(item.name, item.args, { source: item.source });
  if (!result.ok) throw new Error(item.name + ': ' + result.error);
}
if (repliesPath) {
  const replies = await read(repliesPath);
  if (!Array.isArray(replies)) throw new Error('The replies file must be an array of recorded tool calls.');
  for (const reply of replies) {
    if (reply.valid !== true) throw new Error('Recorded tool call must be valid.');
    const result = game.dispatch(reply.name, reply.args, { source: 'model' });
    if (!result.ok) throw new Error(reply.name + ': ' + result.error);
  }
}
const state = game.replay(game.log());
const hash = await hashState(state);
if (hash !== await hashState(game.state)) throw new Error('Replay differs from the recorded state.');
process.stdout.write(JSON.stringify({ hash, turns: game.log().length, stateBytes: Buffer.byteLength(JSON.stringify(state)) }) + '\n');
