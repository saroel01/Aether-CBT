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

// A QuizMaker 11.9 page as the shim sees it: the page starts the player on DOMContentLoaded.
function openQuiz({ root, storage = new Map(), sessionStorage = new Map(), context = {}, started = true, args = {} }) {
	const listeners = {}, ticks = [], messages = [], seen = { reloads: 0, submitted: [], finished: 0 };
	const store = (map) => ({
		getItem: (key) => map.get(key) ?? null, setItem: (key, value) => map.set(key, value), removeItem: (key) => map.delete(key)
	});
	const on = (type, handler) => { (listeners[type] ??= []).push(handler); };
	const location = { origin: 'http://example.test', reload: () => { seen.reloads++; } };
	const window = {
		location, addEventListener: on, localStorage: store(storage), sessionStorage: store(sessionStorage),
		__AETHER__: { webhook: '/api/ispring/webhook', attemptToken: 'token', attemptKey: 'siswa-a', title: 'Kimia XII', ...context },
		postMessage: (message) => messages.push(message),
		fetch: async () => new Response(JSON.stringify({ status: 'success', data: { receipt_id: 'r', submission_status: 'accepted', payload_sha256: 'a'.repeat(64) } })),
		QuizPlayer: {
			start(...given) {
				seen.args = given;
				const question = (id, done) => ({ submitted: () => done, submit: () => seen.submitted.push(id) });
				given[8]({
					initializationCompleteEvent: () => ({ addHandler: (ready) => ready() }),
					persistState: () => ({ answer: 'B' }),
					currentSession: () => started ? {
						slidePoolState: () => ({ questions: () => [question(1, true), question(2, false)] }),
						finish: () => { seen.finished++; }
					} : null
				});
			}
		}
	};
	const document = { addEventListener: on, forms: [], title: 'Judul lama' };
	vm.runInNewContext(shimSource, {
		window, document, navigator: {}, Headers, URLSearchParams, TextDecoder, TextEncoder, Uint8Array, setTimeout,
		atob, btoa, setInterval: (tick) => ticks.push(tick)
	});
	const data = Buffer.from(JSON.stringify(root)).toString('base64');
	listeners.DOMContentLoaded.forEach((run) => run());
	const call = ['content', 'quiz-1', data, 1, 'https://example.test', false, false, 'prompt', () => { seen.pageReady = true; }];
	for (const [i, value] of Object.entries(args)) call[i] = value;
	window.QuizPlayer.start(...call);
	return {
		seen, messages, storage, sessionStorage, window, document, data,
		settings: () => JSON.parse(Buffer.from(seen.args[2], 'base64').toString('utf8')),
		save: () => ticks.forEach((tick) => tick()),
		handIn: () => listeners.message.forEach((run) => run({ origin: location.origin, data: { type: 'aether_force_submit', aether: true } }))
	};
}

const exported = (branching = {}) => ({ d: {
	T: 'Kimia kelas 11 – soal Bu Ani',
	s: { q: { t: { e: true, t: 60 }, st: 'oneByOne', co: true }, r: { ss: { e: false }, ads: { e: true }, sts: { e: true } } },
	sk: { um: false, s: { p: true } },
	sl: { i: { cover: 1 }, au: { form: 1 }, in: [{ rules: 1 }], r: { result: 1 }, g: [{ S: [
		{ C: { chs: ['kunci'] }, s: { a: 3, t: { e: true }, F: { gt: 'byResult', st: 'x' }, e: { pt: 5, p: 1 }, B: { t: 'x', ...branching }, sh: true } }
	] }] }
} });

test('exam settings replace the ones left in iSpring, content stays untouched', () => {
	const quiz = openQuiz({ root: exported() });
	const { d } = quiz.settings();
	assert.equal(d.s.r.ss.e, true);
	assert.equal(d.s.r.ads.e, false);
	assert.equal(d.s.q.t.e, false);
	assert.equal(d.s.q.st, 'allAtOnce');
	assert.equal(d.s.q.co, false);
	assert.equal(d.sk.s.p, false);
	assert.equal(d.sk.um, true); // phones get the player's own layout
	assert.equal(d.T, 'Kimia XII');
	assert.equal(quiz.document.title, 'Kimia XII');
	assert.deepEqual([d.sl.i, d.sl.au], [undefined, undefined]);
	assert.deepEqual(d.sl.in, [{ rules: 1 }]);
	const slide = d.sl.g[0].S[0];
	assert.deepEqual([slide.s.a, slide.s.t.e, slide.s.F.gt], [1, false, 'none']);
	assert.deepEqual([slide.C, slide.s.e, slide.s.sh], [{ chs: ['kunci'] }, { pt: 5, p: 1 }, true]);
	assert.equal(quiz.seen.pageReady, true);
	const sending = (branching) => openQuiz({ root: exported(branching) }).settings().d.s.q.st;
	assert.equal(sending({ next: 2 }), 'oneByOne');
	assert.equal(sending({ t: 'byAnswer' }), 'oneByOne');
	assert.equal(sending({ t: 'byQuestion', pc: 'next' }), 'allAtOnce'); // partial credit, no branch
	assert.equal(sending({ t: 'byQuestion', pc: 'soal-7' }), 'oneByOne');
});

test('a shared computer keeps the answers of each attempt apart', () => {
	const storage = new Map();
	const first = openQuiz({ root: exported(), storage });
	first.save();
	assert.deepEqual([...storage], [['ispring::quiz-1-siswa-a', '{"answer":"B"}']]);
	const opened = (quiz) => quiz.messages.find((m) => m.type === 'aether_quiz_opened').restored;
	assert.equal(opened(first), false);
	const second = openQuiz({ root: exported(), storage, context: { attemptKey: 'siswa-b' } });
	assert.equal(second.seen.args[1], 'quiz-1-siswa-b');
	assert.equal(opened(second), false);
	const back = openQuiz({ root: exported(), storage });
	assert.equal(back.seen.args[7], 'always');
	assert.equal(opened(back), true);
});

test('the saved answers leave the computer once the server has them', async () => {
	const quiz = openQuiz({ root: exported() });
	quiz.save();
	assert.equal(quiz.storage.size, 1);
	await quiz.window.fetch('/x', { body: 'dr=sample-result' });
	await new Promise((resolve) => setTimeout(resolve, 20));
	quiz.save();
	assert.equal(quiz.storage.size, 0);
});

test('handing in submits what is left and finishes once', () => {
	const quiz = openQuiz({ root: exported() });
	quiz.handIn();
	quiz.handIn();
	assert.deepEqual(quiz.seen.submitted, [2]);
	assert.equal(quiz.seen.finished, 1);
});

test('handing in from the instructions reopens the quiz without them, once', () => {
	const sessionStorage = new Map();
	const quiz = openQuiz({ root: exported(), sessionStorage, started: false });
	quiz.handIn();
	assert.equal(quiz.seen.reloads, 1);
	const reopened = openQuiz({ root: exported(), sessionStorage });
	assert.equal(reopened.settings().d.sl.in, undefined);
	const other = openQuiz({ root: exported(), sessionStorage, context: { attemptKey: 'siswa-b' } });
	assert.deepEqual(other.settings().d.sl.in, [{ rules: 1 }]);
});

test('an unknown export runs exactly as it was made', () => {
	const odd = openQuiz({ root: { other: true } });
	assert.equal(odd.seen.args[2], odd.data);
	const quiz = openQuiz({ root: exported(), args: { 7: 'something-new' } });
	assert.equal(quiz.seen.args[1], 'quiz-1');
	assert.equal(quiz.seen.args[2], quiz.data);
});
