var SELECTORS = SELECTORS || {
  messageContainer: '[data-qa="message_container"]',
  msgTimestamp: 'data-msg-ts',
  channelId: 'data-msg-channel-id',
  senderButton: '[data-qa="message_sender_name"]',
  senderId: 'data-message-sender',
  messageText: '[data-qa="message-text"]',
  richTextFallback: '.c-message__message_blocks--rich_text',
  timestamp: 'a.c-timestamp',
  timestampData: 'data-ts',
  threadRoot: '.c-message_kit__thread_message--root',
  threadMessage: '.c-message_kit__thread_message',
  flexpane: '.p-flexpane',
  threadsView: '.p-threads_view',
  unreadsView: '.p-unreads_view',
  unreadsHeader: '[data-qa="unreads_view_header"]',
  unreadsHeaderChannel: '[data-qa="all_unreads_header_channel_name"] [data-channel-id]',
  inlineChannelName: '[data-qa="inline_channel_entity__name"]',
  primaryPane: '.p-view_contents--primary',
  channelHeader: '[data-qa="channel_name"]',
  droppableThread: 'data-droppable-thread',
};

if (typeof module !== 'undefined') module.exports = SELECTORS;
