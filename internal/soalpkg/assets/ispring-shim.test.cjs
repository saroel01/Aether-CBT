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
			return new Response(JSON.stringify({
				status: 'success',
				data: { receipt_id: 'test-receipt', submission_status: 'accepted', payload_sha256: 'a'.repeat(64) }
			}), { headers: { 'Content-Type': 'application/json', 'X-Aether-Receipt-Id': 'test-receipt' } });
		},
		postMessage: (message, origin) => notify({ message, origin })
	};
	vm.runInNewContext(source, { window, Headers, URLSearchParams, navigator: {}, setInterval: () => {} });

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


const shimSource = fs.readFileSync(path.join(__dirname, 'ispring-shim.js'), 'utf8');

for (const mode of ['fetch', 'xhr', 'form']) {
	test(`${mode}: generic proxy 200 does not erase a pending result or signal success`, {timeout: 2000}, async () => {
		const result = await playSubmission(mode, () => new Response('<html>Maintenance</html>'));
		assert.equal(result.ok, false);
		assert.notEqual(result.quarantined, true);
		assert.match(result.payload, /dr=sample-result/);
		assert.match(result.payload, /attempt_token=test-attempt/);
	});

	test(`${mode}: durable acceptance, already graded, and quarantine keep distinct states`, {timeout: 2000}, async () => {
		for (const [status, state, ok, quarantined] of [
			[200, 'grading', true, false],
			[200, 'approved', true, false],
			[202, 'pending_review', false, true]
		]) {
			const result = await playSubmission(mode, () => new Response(JSON.stringify({
				status: 'success',
				data: { receipt_id: 'rcpt-test', submission_status: state, payload_sha256: 'a'.repeat(64) }
			}), {status}));
			assert.equal(result.ok, ok);
			assert.equal(!!result.quarantined, quarantined);
			assert.equal(result.receiptId, 'rcpt-test');
			assert.equal(result.submissionStatus, state);
		}
	});
}

async function playSubmission(mode, response) {
	let notify;
	const message = new Promise((resolve) => { notify = resolve; });
	const window = {
		location: { origin: 'http://example.test' },
		__AETHER__: { webhook: '/api/ispring/webhook', attemptToken: 'test-attempt', tenantId: '1', sid: 'student-1' },
		fetch: async () => response(),
		postMessage: (result) => { if (result.type === 'aether_result') notify(result); }
	};
	class XHR {
		listeners = {};
		open() {}
		setRequestHeader() {}
		getResponseHeader(name) { return this.result.headers.get(name); }
		addEventListener(type, cb) { this.listeners[type] = cb; }
		send() {
			this.result = response();
			this.status = this.result.status;
			this.result.text().then((txt) => {
				this.responseText = txt;
				this.listeners.load();
			});
		}
	}
	class Form {
		values = [['dr', 'sample-result']];
		appendChild(input) { this.values.push([input.name,input.value]); }
		submit() {}
	}
	class FormData {
		constructor(form) { this.values = form?.values ? [...form.values] : []; }
		has(name) { return this.values.some(([k]) => k === name); }
		forEach(f) { return this.values.forEach(([k,v]) => f(v,k)); }
		append(name, value) { this.values.push([name,value]); }
	}
	window.XMLHttpRequest = XHR;
	vm.runInNewContext(shimSource, {
		window, Headers, FormData, URLSearchParams, HTMLFormElement: Form, navigator: {},
		fetch: (...args) => window.fetch(...args), document: {createElement: () => ({})},
		setInterval: () => {}
	});
	if (mode === 'xhr') new XHR().send('dr=sample-result');
	else if (mode === 'form') new Form().submit();
	else await window.fetch('/original-quiz-submit', {body:'dr=sample-result'});
	return message;
}

test('the complete final report is captured even while the first request is awaiting a reply', {timeout: 2000}, async () => {
	let deliver;
	const response = new Promise((resolve) => { deliver = resolve; });
	const messages = [];
	const window = {
		location: {origin:'http://example.test'},
		__AETHER__: {webhook:'/api/ispring/webhook',attemptToken:'test-attempt',tenantId:'1',sid:'student-1'},
		fetch: () => response,
		postMessage: (message) => messages.push(message)
	};
	vm.runInNewContext(shimSource, {window, Headers, URLSearchParams, navigator:{}, setInterval:()=>{}});
	const submitted = window.fetch('/previous', {body:'sp=1&tp=1&dr=sample-result'});
	await new Promise((resolve) => setImmediate(resolve));
	assert.equal(messages[0]?.type, 'aether_submission_started');
	assert.match(messages[0].payload, /sp=1&tp=1&dr=sample-result&attempt_token=test-attempt/);
	assert.equal(messages.some((item) => item.type === 'aether_result'), false);
	deliver(new Response('<html>Unconfirmed</html>'));
	await submitted;
});

test('untrusted iSpring markup does not publish a question count', () => {
	const messages = [];
	const window = {
		location: { origin: 'http://example.test' },
		__AETHER__: { webhook: '/api/ispring/webhook' },
		postMessage: (message) => messages.push(message)
	};
	const document = {
		querySelectorAll(selector) {
			// One multi-select question with two checked controls, one matching question
			// with no checkboxes or text inputs. Neither is a stable question count.
			if (selector.includes(':checked')) return [{}, {}];
			if (selector.includes('[class*="question"]')) return [{}];
			return [];
		}
	};
	vm.runInNewContext(shimSource, {
		window, document, navigator: {}, setInterval: (tick) => tick()
	});
	assert.equal(messages.some((message) => message.type === 'aether_progress'), false);
});
