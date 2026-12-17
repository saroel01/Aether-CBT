/** Tie a suggestion to a single request and discard results after the inputs change. */
export function latestStaffingRequest() {
	let revision = 0;
	return {
		begin: (): number => ++revision,
		invalidate: (): void => { revision++; },
		isCurrent: (request: number): boolean => request === revision
	};
}
