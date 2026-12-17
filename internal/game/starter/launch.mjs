const manifest = /*hr:manifest*/{"version":1,"assets":{}}/*/hr:manifest*/;
const config = /*hr:starter*/{}/*/hr:starter*/;
const sdk = window.sdk;
const language = document.documentElement.lang || navigator.language || 'en';
const copy = ({
  en: ['Collect', 'Round complete', 'The game could not load.'],
  'zh-Hant': ['收集', '本局完成', '遊戲載入失敗。'],
  'zh-Hans': ['收集', '本局完成', '游戏加载失败。'],
  ja: ['集める', 'ラウンド終了', 'ゲームを読み込めませんでした。'],
  ko: ['모으기', '라운드 완료', '게임을 불러오지 못했어요.'],
})[language] || ['Collect', 'Round complete', 'The game could not load.'];

function asset(key) {
  const url = manifest.assets[key]?.url;
  if (!url) throw new Error('Missing manifest URL for ' + key);
  return new URL(url, location.origin).href;
}

async function start() {
  if (!sdk?.stage) return;
  sdk.stage.open('full');
  const stage = sdk.stage.el();
  const panel = document.createElement('section');
  const canvas = document.createElement('div');
  canvas.style.minHeight = '160px';
  const button = document.createElement('button');
  button.type = 'button';
  button.textContent = copy[0];
  button.style.minHeight = '44px';
  const status = document.createElement('output');
  status.setAttribute('aria-live', 'polite');
  panel.append(canvas, button, status);
  stage.replaceChildren(panel);
  let adapter;
  let unsubscribe;
  sdk.on?.('dispose', () => {
    unsubscribe?.();
    adapter?.unmount();
    panel.remove();
  });
  try {
    const { createGame } = await import(asset(config.core));
    const { default: definition } = await import(asset(config.definition));
    const game = createGame(definition, sdk, { assetManifest: manifest });
    await game.save?.restore?.();
    const draw = () => {
      const n = game.state.count;
      status.textContent = n === 5 ? ' 5 / 5 · ' + copy[1] : ' ' + n + ' / 5';
      button.disabled = n === 5;
    };
    unsubscribe = game.on('state:change', draw);
    button.addEventListener('click', () => game.dispatch('collect', {}));
    draw();
    if (config.engine === 'phaser') {
      const { default: Phaser } = await import(asset(config.phaser));
      const { createPhaserAdapter } = await import(asset(config.adapter));
      let dot;
      const render = ({ game }) => dot.setScale(1 + game.state.count / 5);
      adapter = createPhaserAdapter({ Phaser, sdk, scene: {
        create(ctx) { dot = ctx.scene.add.circle(78, 76, 24, 0x5c8de8); render(ctx); },
        onEvents: render,
      } });
      await adapter.mount(canvas, game);
    } else if (config.engine === 'three') {
      const { THREE, createThreeAdapter } = await import(asset(config.adapter));
      let box;
      const render = ({ game }) => { box.rotation.y = game.state.count * Math.PI / 5; };
      adapter = createThreeAdapter({ THREE, sdk, scene: {
        create(ctx) {
          box = new THREE.Mesh(new THREE.BoxGeometry(1, 1, 1), new THREE.MeshNormalMaterial());
          ctx.scene.add(box);
          ctx.camera.position.set(2, 2, 4);
          ctx.camera.lookAt(0, 0, 0);
          render(ctx);
        },
        onEvents: render,
      } });
      await adapter.mount(canvas, game);
    } else if (config.engine === 'godot') {
      const hasExport = manifest.assets['godot/game.js'] && manifest.assets['godot/game.wasm'] && manifest.assets['godot/game.pck'];
      if (hasExport) {
        const { createGodotAdapter } = await import(asset(config.adapter));
        const files = {
          loader: 'godot/game.js',
          wasm: 'godot/game.wasm',
          pck: 'godot/game.pck',
          ...(manifest.assets['godot/game.audio.worklet.js'] ? { worklet: 'godot/game.audio.worklet.js' } : {}),
          ...(manifest.assets['godot/game.audio.position.worklet.js'] ? { positionWorklet: 'godot/game.audio.position.worklet.js' } : {}),
        };
        adapter = createGodotAdapter({ sdk, files });
        await adapter.mount(canvas, game);
      } else {
        canvas.hidden = true;
      }
    } else {
      canvas.hidden = true;
    }
  } catch (error) {
    adapter?.unmount();
    button.disabled = true;
    status.textContent = copy[2];
    console.warn(error);
  }
}

void start();
