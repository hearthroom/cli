export default {
  id: 'counter-starter',
  saveVersion: 1,
  initial: () => ({ count: 0 }),
  commands: {
    collect: {
      description: 'Collect one token',
      sources: ['player', 'model'],
      schema: { type: 'object', additionalProperties: false },
      validate: state => state.count < 5 ? null : 'Round complete',
      apply(state) {
        state.count++;
        return [{ type: 'token:collected', count: state.count }];
      },
    },
  },
};
