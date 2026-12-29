import {Call} from '@wailsio/runtime';
export const rpc=<T,>(method:string,...args:unknown[])=>Call.ByName('github.com/smae1993/termigo/internal/workspace.Service.'+method,...args) as Promise<T>;
