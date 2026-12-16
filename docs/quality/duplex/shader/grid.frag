#version 120
uniform vec2 u_resolution;
uniform float u_time;

void main() {
    vec2 p = fract(2.0 * gl_FragCoord.xy / u_resolution) * 2.0 - 1.0;
    float d=dot(p,p); vec2 g=gl_FragCoord.xy/u_resolution; float ti=2.0*mod(floor(2.0*g.x),2.0)+mod(floor(2.0*g.y),2.0);
    if (d > 0.64) { gl_FragColor = vec4(0.03,0.03,0.05,1.0); return; }
    float q=sqrt(.64-d), b=.8*u_time, cn=cos(b), sn=sin(b); vec3 n=vec3(p.x, cn*p.y-sn*q, sn*p.y+cn*q)/.8;
    float light = 0.4 + 0.6 * max(0.0, dot(n, normalize(vec3(-0.4,0.7,1.0))));
    float a = 0.6 * u_time; float c = cos(a), s = sin(a); vec3 r = vec3(c*n.x - s*n.y, s*n.x + c*n.y, n.z);
    vec3 color = mix(vec3(0.9,0.1,0.1), vec3(0.1,0.3,0.95), 0.5 + 0.5 * sin((6.*r.x+4.*r.y+3.*r.z)*(1.+ti)));
    gl_FragColor = vec4(color * light, 1.0);
}
