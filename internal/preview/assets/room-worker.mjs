/**
 * Same-origin SharedWorker hosting the single local fake-room simulator (`room-local.mjs`)
 * for `hearthroom game preview --serve --players N`.
 *
 * All browser tabs and side-by-side iframes on 127.0.0.1:<port> connect here via MessagePort.
 */
import { createLocalRooms } from '/__hr_preview/room-local.mjs';
import { createRoomHub } from '/__hr_preview/room-hub.mjs';

const hub = createRoomHub(createLocalRooms);

// Keep room timers ticking even if all player tabs are backgrounded.
const heartbeat = setInterval(() => {
  hub.settle().catch(() => {});
}, 1000);
heartbeat?.unref?.();

self.onconnect = (event) => {
  const port = event.ports[0];
  if (!port) return;
  hub.attachPort(port);
};
