<!-- Offline by design: an open book, hills and sunrise without a canvas/GPU dependency. -->
<svg viewBox="0 0 480 640" preserveAspectRatio="xMidYMid slice" class="absolute inset-0 h-full w-full" aria-hidden="true" focusable="false">
	<defs>
		<linearGradient id="sky" x2="0" y2="1">
			<stop stop-color="#102c42" />
			<stop offset=".62" stop-color="#176c74" />
			<stop offset="1" stop-color="#58a6a7" />
		</linearGradient>
		<linearGradient id="sun" x2="0" y2="1">
			<stop stop-color="#fff8de" />
			<stop offset="1" stop-color="#ffc694" />
		</linearGradient>
		<linearGradient id="paper">
			<stop stop-color="#deeceb" />
			<stop offset=".52" stop-color="#fcf9eb" />
			<stop offset="1" stop-color="#a5cfcf" />
		</linearGradient>
		<path id="sheet" d="M240 422Q177 368 47 413L104 361Q186 334 240 411Z" />
		<path id="wave" d="M-4 475C142 405 168 484 290 466S444 420 490 430" />
	</defs>
	<path fill="url(#sky)" d="M0 0H480V640H0Z" />
	<g stroke="#9cdbd9" fill="none" opacity=".23">
		{#each [100,133,174,223,280,345] as r}
			<circle cx="240" cy="303" {r} />
		{/each}
	</g>
	<g fill="#dbf7f5">
		{#each [[39,202],[110,86],[388,206],[202,170],[264,104],[71,272],[437,96],[350,260]] as p}
			<circle cx={p[0]} cy={p[1]} r="1.5" />
		{/each}
		<path d="M130 172l2.5 11 9 2-9 2-2.5 11-2.5-11-9-2 9-2zM332 116l2 8 7 2-7 2-2 8-2-8-7-2 7-2z" />
	</g>
	<circle cx="240" cy="303" r="70" fill="url(#sun)" />
	<path d="M0 294L62 326 145 296 249 341 361 270 480 322V500H0Z" fill="#76bcb8" />
	<path d="M0 285L167 356 268 331 423 374 480 338V520H0Z" fill="#428d91" />
	<path d="M0 365Q125 313 240 395Q387 286 480 305V640H0Z" fill="#1f636f" />
	<path d="M0 363Q128 340 240 421Q357 341 480 399V640H0Z" fill="#12374c" />
	<g stroke="#5cb6b2" fill="none" opacity=".37">
		{#each Array(19) as _, i}
			<use href="#wave" transform="translate(0 {i * 12})" />
		{/each}
	</g>
	<path d="M34 416Q163 388 240 428Q314 389 446 416L446 426Q322 407 260 440Q240 454 220 440Q146 408 34 426Z" fill="#0a283c" />
	<path d="M34 411Q163 374 240 417Q314 377 446 411L446 420Q321 396 260 432Q240 446 220 432Q155 398 34 420Z" fill="#53c6b4" />
	<g stroke="#749fa4" stroke-width="1.2" fill="url(#paper)">
		{#each [false,true] as mirror}
			<g transform={mirror ? 'translate(480 0) scale(-1 1)' : undefined}>
				{#each [7,3,-1,-5] as dy}
					<use href="#sheet" transform="translate(0 {dy})" />
				{/each}
				<path d="M240 418Q195 353 63 392L112 329Q205 307 240 384Z" />
				<path d="M240 418Q199 337 83 364L138 297Q211 291 240 380Z" />
			</g>
		{/each}
	</g>
	<path d="M266 343Q281 265 370 208Q309 273 300 337L281 328Z" fill="#53c6b4" />
	<path d="M146 263Q177 273 194 310L168 305Z" fill="#b5e5da" />
</svg>
