import { apiUrl } from '#lib/api/client.js';
import { authState } from '#lib/stores/auth.svelte.js';
import { ApiError } from '#lib/utils/errors.js';

export type SchoolImage = 'logo' | 'stamp' | 'principal' | 'deputy';
export interface SchoolIdentity {
 version: number;
 name: string;
 address: string;
 principal_id: number;
 principal_name: string;
 deputy_id: number;
 deputy_name: string;
}
export interface SchoolProfile extends SchoolIdentity {
 assets: Record<SchoolImage,boolean>;
 teachers?: {id:number; name:string}[];
 outdated:boolean;
}
export interface SchoolDuty {
 assignment:number;
 needs_replacement:boolean;
 session:number;
 start:string;
 end:string;
 wave:string;
 exam:string;
 subject:string;
 room_id:number;
 room:string;
 first:string;
 second:string;
}
export type MatrixWave = Pick<SchoolDuty,'session'|'start'|'end'|'wave'|'exam'|'subject'>;
export type MatrixCell = Pick<SchoolDuty,'first'|'second'|'needs_replacement'>;
export interface SchoolScheduleBlock {
 date: string;
 part: number;
 parts: number;
 waves: MatrixWave[];
 rooms: {room_id:number;name:string;cells:(MatrixCell|null)[]}[];
}
export interface SchoolSchedule {
 school:SchoolProfile;
 revision:string;
 can_sign:boolean;
 duties:SchoolDuty[];
 blocks:SchoolScheduleBlock[];
}

export async function schedulePDF(query:string, revision:string, signed:boolean):Promise<Blob>{
 const parameters=new URLSearchParams(query);
 if (!signed) parameters.set('revision',revision);
 const response=await fetch(apiUrl('/admin/supervisor-schedule/pdf?'+parameters.toString()), {
  method:signed?'POST':'GET',
  headers:{Authorization:'Bearer '+authState.token,'X-Tenant-ID':String(authState.tenantId),'Content-Type':'application/json'},
  body:signed?JSON.stringify({approval:'sign',revision}):undefined,
  signal:AbortSignal.timeout(30000)
 });
 if (!response.ok || response.headers.get('content-type')!=='application/pdf') {
  const result=await response.json().catch(()=>null);
  if(response.status===401)authState.logout();
  throw new ApiError(result?.error||'Tidak dapat membuat PDF jadwal.',response.status);
 }
 return response.blob();
}
