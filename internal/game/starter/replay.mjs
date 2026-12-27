import { readFile, stat } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';
import { resolve } from 'node:path';

const [dir, core, logPath, repliesPath, fields] = process.argv.slice(2);
const definitionFile = 'assets/game/definition.mjs';

// All diagnostics are authored here. An uncaught Node error can put an entire
// minified bundle (or private arguments) ahead of the useful part of the error.
let diagnostic = 'core_load: check the installed game-core module.';
async function read(path, flag) {
  diagnostic = 'invalid_input: check the file and JSON for ' + flag + '.';
  return JSON.parse(await readFile(path, 'utf8'));
}

// JSON Pointer paths only. Never put the contents of a changed subtree in
// the trace, even if an author selected its parent.
function changes(before, after) {
  const paths = [];
  function walk(a, b, path) {
    if (a === b) return;
    if (a && b && typeof a === 'object' && typeof b === 'object' &&
        Array.isArray(a) === Array.isArray(b)) {
      const keys = new Set([...Object.keys(a), ...Object.keys(b)]);
      for (const key of keys) {
        const part = key.replaceAll('~', '~0').replaceAll('/', '~1');
        walk(Object.hasOwn(a, key) ? a[key] : undefined,
             Object.hasOwn(b, key) ? b[key] : undefined, path + '/' + part);
      }
    } else {
      paths.push(path);
    }
  }
  walk(before, after, '');
  return paths.sort();
}

function selected(state, paths) {
  const result = Object.create(null);
  for (const path of paths) {
    let value = state;
    for (const part of path.slice(1).split('/')) {
      const key = part.replaceAll('~1', '/').replaceAll('~0', '~');
      if (Array.isArray(value) && !/^(0|[1-9][0-9]*)$/.test(key)) throw new Error();
      value = value && typeof value === 'object' && Object.hasOwn(value, key) ? value[key] : undefined;
    }
    if (typeof value !== 'number' || !Number.isFinite(value)) throw new Error();
    result[path] = value;
  }
  return result;
}

async function replay() {
  const { createGame, hashState } = await import(pathToFileURL(resolve(dir, core)));
  const file = resolve(dir, definitionFile);
  diagnostic = 'definition_missing: missing ' + definitionFile + '. Create it with an export default game definition.';
  if (!(await stat(file)).isFile()) throw new Error();
  diagnostic = 'definition_load: could not load ' + definitionFile + '. Check syntax and imported files.';
  const module = await import(pathToFileURL(file));
  if (!Object.hasOwn(module, 'default')) {
    diagnostic = 'definition_default: ' + definitionFile + ' needs an export default game definition.';
    throw new Error();
  }
  const record = logPath ? await read(logPath, '--log') : [];
  const log = Array.isArray(record) ? { seed: 'local', commands: record } : record;
  diagnostic = 'invalid_log: use a command array or an object with a string seed and a commands array.';
  if (typeof log?.seed !== 'string' || !Array.isArray(log.commands)) throw new Error();

  diagnostic = 'definition_invalid: invalid ' + definitionFile + '. Check id, saveVersion, initial and command schemas.';
  const definition = module.default;
  if (!definition || typeof definition !== 'object') throw new Error();
  const game = createGame(definition, {}, { seed: log.seed });
  const paths = fields ? JSON.parse(fields) : [];
  const trace = fields ? {
    version: 1, rules: definition.id + '.v' + definition.saveVersion,
    start: await hashState({ seed: log.seed, state: game.state }),
    scope: 'local', profile: 'game-core', alignment: 'position', complete: true,
    paths, applied: [],
  } : undefined;

  let step = 0;
  function dispatch(item, model) {
    step++;
    diagnostic = 'command_rejected: step ' + step + '. Check command name, source, arguments and rule conditions.';
    const before = trace && structuredClone(game.state);
    const result = game.dispatch(item.name, item.args, { source: model ? 'model' : item.source });
    if (!result.ok) throw new Error();
    if (trace) {
      diagnostic = 'trace_failed: check events and state at step ' + step + '. Each --trace-value must point to a number after every step.';
      const after = game.state;
      trace.applied.push({
        command: item.name, events: result.events.map(event => event.type),
        changes: changes(before, after),
        ...(paths.length ? { values: selected(after, paths) } : {}),
      });
    }
  }
  for (const item of log.commands) dispatch(item, false);
  if (repliesPath) {
    const replies = await read(repliesPath, '--replies');
    diagnostic = 'invalid_replies: use an array of recorded tool calls with name, args and valid: true.';
    if (!Array.isArray(replies) || replies.some(item => item?.valid !== true)) throw new Error();
    for (const reply of replies) dispatch(reply, true);
  }
  diagnostic = 'replay_mismatch: check that the recorded commands reproduce the same state from the same seed.';
  const rows = game.log();
  const state = game.replay(rows);
  const hash = await hashState(state);
  if (hash !== await hashState(game.state)) throw new Error();
  return { hash, turns: rows.length, stateBytes: Buffer.byteLength(JSON.stringify(state)), trace };
}

try {
  process.stdout.write(JSON.stringify(await replay()) + '\n');
} catch {
  process.stdout.write(JSON.stringify({ diagnostic }) + '\n');
}
