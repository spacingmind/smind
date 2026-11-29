/** True only in the hosted web client build (ADR-0052); a build-time constant, so every other bundle drops src/hosted/**. */
export const IS_HOSTED: boolean = __SMIND_HOSTED__;
