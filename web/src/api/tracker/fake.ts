import {createFakeDaily} from './fakeDaily.ts'
import {createFakeLists} from './fakeLists.ts'
import {createFakeOverview} from './fakeOverview.ts'
import {createFakeTicket} from './fakeTicket.ts'
import type {TrackerApi} from './types.ts'

export const createFakeTracker = (delayMs: number): TrackerApi => ({...createFakeLists(delayMs), ...createFakeTicket(delayMs), ...createFakeOverview(delayMs), ...createFakeDaily(delayMs)})
