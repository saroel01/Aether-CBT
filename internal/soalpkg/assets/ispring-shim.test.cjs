const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { test } = require('node:test');
const vm = require('node:vm');

test('iSpring initializes and submits when Location methods are read-only', { timeout: 2000 }, async () => {
	const source = fs.readFileSync(path.join(__dirname, 'ispring-shim.js'), 'utf8');
	const load = function () {};
	const location = { origin: 'http://example.test' };
	Object.defineProperties(location, {
		assign: { value: load },
		replace: { value: load }
	});
	let request;
	let notify;
	const ack = new Promise((resolve) => { notify = resolve; });
	const window = {
		location,
		__AETHER__: { webhook: '/api/ispring/webhook', attemptToken: 'test-attempt', tenantId: '1', sid: 'student-1' },
		fetch: async (url, init) => {
			request = { url, init };
			return new Response('{}', { headers: { 'X-Aether-Receipt-Id': 'test-receipt' } });
		},
		postMessage: (message, origin) => notify({ message, origin })
	};
	vm.runInNewContext(source, { window, Headers, navigator: {}, setInterval: () => {} });

	await window.fetch('/original-quiz-submit', { body: 'dr=sample-result' });
	assert.equal(request.url, '/api/ispring/webhook');
	assert.equal(request.init.method, 'POST');
	assert.equal(request.init.body, 'dr=sample-result&attempt_token=test-attempt&tenant_id=1&sid=student-1');
	assert.equal(request.init.headers.get('X-Aether-Client-Protocol'), '2');
	const { message, origin } = await ack;
	assert.equal(message.ok, true);
	assert.equal(message.type, 'aether_result');
	assert.equal(message.receiptId, 'test-receipt');
	assert.equal(origin, 'http://example.test');
	assert.equal(window.location.assign, load);
	assert.equal(window.location.replace, load);
});
