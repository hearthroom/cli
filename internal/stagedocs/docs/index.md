# Stage API

Everything a Hearthroom card's scripts and styles can use. Read the topic you need, or all of them in one file.

- [First steps](https://sukisuki.ai/en/developers/stage/start.md): What a card can add to the chat page, a first card with a screen and a saved value, and where to read on.
- [Start, events and functions](https://sukisuki.ai/en/developers/stage/lifecycle.md): The order in which a page starts, how a script listens to events, and how it finds out what a page offers.
- [Card formats](https://sukisuki.ai/en/developers/stage/card-formats.md): What the format of a card changes, and how to move a card here from another platform.
- [Opening page and opening choices](https://sukisuki.ai/en/developers/stage/opening.md): What the player sees before the first message, and how a page of your own can start the chat.
- [Messages](https://sukisuki.ai/en/developers/stage/messages.md): Send a message for the player, follow what the AI writes, add to a message bubble, and change a reply.
- [The input box](https://sukisuki.ai/en/developers/stage/input.md): Read and fill the box the player types in, or hide it and use your own.
- [Saves and cache](https://sukisuki.ai/en/developers/stage/saves.md): Keep a player's progress across visits and devices with `sdk.save`, and keep temporary values for one page load with `sdk.cache`.
- [Several AIs in one card](https://sukisuki.ai/en/developers/stage/contexts.md): Give a character, a faction or a referee its own AI conversation with `sdk.context`, run several at once, and decide what reaches the chat.
- [Models and cost of a context](https://sukisuki.ai/en/developers/stage/context-models.md): Let the player choose the model for a context, show what a call costs, and set one budget for several calls.
- [One event stream for several AIs](https://sukisuki.ai/en/developers/stage/channel.md): Write what happens in a game once with `sdk.channel`, and let every AI at the table read only the part it is allowed to see.
- [Card values](https://sukisuki.ai/en/developers/stage/state.md): Read the values the story keeps exact, such as money or affection, with `sdk.state`, show them, and change them from your script.
- [Card tools](https://sukisuki.ai/en/developers/stage/tools.md): Let the AI answer with checked data, such as a move or a score, that your script can act on.
- [Page layout and the author stage](https://sukisuki.ai/en/developers/stage/layout.md): The parts of the chat page a card can find, the places where it can put its own controls, and the stage for a screen of its own.
- [Styles and colours](https://sukisuki.ai/en/developers/stage/styles.md): Where the styles of a card are written, which one wins, and the variables that change bubbles, input box and background.
- [Display rules](https://sukisuki.ai/en/developers/stage/rules.md): Turn what the AI writes into panels, buttons and pictures. The AI still reads its own text.
- [Scripts](https://sukisuki.ai/en/developers/stage/scripts.md): Where the JavaScript of a card is written, when it runs, and what it can reach.
- [Names and languages](https://sukisuki.ai/en/developers/stage/player.md): Read the names and pictures of the player and the character, and show Chinese text in the form the player reads, Traditional or Simplified.
- [Model and reply state](https://sukisuki.ai/en/developers/stage/generation.md): Show which model answers, what the AI is doing, and why a reply failed.
- [Conversation saves](https://sukisuki.ai/en/developers/stage/archives.md): List, open, copy and start conversations with this card, for example from a load screen of its own.
- [Conversation history](https://sukisuki.ai/en/developers/stage/history.md): Read all messages of the conversation, also those that are not on the page, and notice every change.
- [Share links](https://sukisuki.ai/en/developers/stage/share.md): Make a link that tells the card what a friend has chosen, draw a QR code for it, and collect the friends' answers.
- [Votes, counters and rankings](https://sukisuki.ai/en/developers/stage/shared.md): Numbers that all players of a card share, such as a vote, a common goal, or a list of the best.
- [Extensions](https://sukisuki.ai/en/developers/stage/workshop.md): Read which extensions are active in the conversation, switch the author's own DLC, and switch groups of its Lorebook.
- [Multiplayer rooms](https://sukisuki.ai/en/developers/stage/rooms.md): Use sdk.room to connect two players, exchange messages, share private data, hand over control and call room AI.
- [Error codes](https://sukisuki.ai/en/developers/stage/errors.md): Every `error.code` that `sdk` gives, what it means, and which ones are worth another try.
- [Limits](https://sukisuki.ai/en/developers/stage/limits.md): All sizes and numbers in one place.

- [All topics in one file](https://sukisuki.ai/en/developers/stage-full.md)
